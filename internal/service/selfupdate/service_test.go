package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUpdateDownloadsVerifiesAndReplacesExecutable(t *testing.T) {
	const version = "v1.2.3"
	assetName, binaryName, err := releaseAssetName(version, "linux", "amd64")
	require.NoError(t, err)
	archive := tarGzAsset(t, assetName, binaryName, []byte("new executable"))
	client, transport := releaseClient(version, assetName, archive, hexDigest(archive))

	executable := writeExecutable(t, []byte("old executable"))
	service := testService(client, executable, "linux", "amd64")

	events := make([]ProgressEvent, 0, 4)
	result, err := service.UpdateWithProgress(context.Background(), "latest", func(event ProgressEvent) {
		events = append(events, event)
	})
	require.NoError(t, err)
	require.Equal(t, version, result.Version)
	resolvedExecutable, err := filepath.EvalSymlinks(executable)
	require.NoError(t, err)
	require.Equal(t, resolvedExecutable, result.ExecutablePath)
	require.False(t, result.RestartRequired)
	content, err := os.ReadFile(executable)
	require.NoError(t, err)
	require.Equal(t, []byte("new executable"), content)
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(executable)
		require.NoError(t, statErr)
		require.NotZero(t, info.Mode().Perm()&0o111, "updated executable must preserve executable bits")
		require.Equal(t, os.FileMode(0o755), info.Mode().Perm())
	}
	require.Equal(t, []string{"/releases/latest", "/assets/" + assetName, "/assets/checksums.txt"}, transport.requested)
	require.Equal(t, []Stage{StageResolveRelease, StageDownloadAsset, StageVerifyAsset, StageInstallAsset}, uniqueStages(events))
	require.NotEmpty(t, events)
	var downloadEvent ProgressEvent
	for _, event := range events {
		if event.Stage == StageDownloadAsset && event.Downloaded > 0 {
			downloadEvent = event
			break
		}
	}
	require.Greater(t, downloadEvent.Downloaded, int64(0))
	require.Greater(t, downloadEvent.Total, int64(0))
}

func uniqueStages(events []ProgressEvent) []Stage {
	stages := make([]Stage, 0, len(events))
	for _, event := range events {
		if len(stages) == 0 || stages[len(stages)-1] != event.Stage {
			stages = append(stages, event.Stage)
		}
	}
	return stages
}

func TestNewUsesBoundedHTTPClient(t *testing.T) {
	service := New()
	require.NotNil(t, service.httpClient)
	require.Equal(t, 2*time.Minute, service.httpClient.Timeout)
	require.NotNil(t, service.httpClient.CheckRedirect)
}

func TestUpdateEnforcesHTTPSAndRejectsInsecureRedirect(t *testing.T) {
	const version = "v1.2.3"
	assetName, binaryName, err := releaseAssetName(version, "linux", "amd64")
	require.NoError(t, err)
	archive := tarGzAsset(t, assetName, binaryName, []byte("new executable"))

	t.Run("rejects http apiBaseURL", func(t *testing.T) {
		client, _ := releaseClient(version, assetName, archive, hexDigest(archive))
		service := testService(client, writeExecutable(t, []byte("old")), "linux", "amd64")
		service.apiBaseURL = "http://example.invalid"
		_, err := service.Update(context.Background(), "latest")
		require.Error(t, err)
		require.Contains(t, err.Error(), "https")
	})

	t.Run("rejects http asset download URL", func(t *testing.T) {
		transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
			body := fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q}]}`,
				version, assetName, "http://example.invalid/assets/"+assetName, "https://example.invalid/assets/checksums.txt")
			return newHTTPResponse(http.StatusOK, []byte(body)), nil
		})
		service := testService(&http.Client{Transport: transport}, writeExecutable(t, []byte("old")), "linux", "amd64")
		_, err := service.Update(context.Background(), "latest")
		require.Error(t, err)
		require.Contains(t, err.Error(), "https")
	})

	t.Run("rejects redirect from https to http", func(t *testing.T) {
		transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
			resp := newHTTPResponse(http.StatusFound, nil)
			resp.Header.Set("Location", "http://evil.invalid/release")
			return resp, nil
		})
		service := testService(&http.Client{Transport: transport}, writeExecutable(t, []byte("old")), "linux", "amd64")
		_, err := service.Update(context.Background(), "latest")
		require.Error(t, err)
		require.Contains(t, err.Error(), "redirect blocked")
	})
}

func TestUpdateEnforcesSizeLimits(t *testing.T) {
	const version = "v1.2.3"
	assetName, binaryName, err := releaseAssetName(version, "linux", "amd64")
	require.NoError(t, err)
	archive := tarGzAsset(t, assetName, binaryName, bytes.Repeat([]byte("A"), 2048))

	t.Run("rejects oversized archive download", func(t *testing.T) {
		client, _ := releaseClient(version, assetName, archive, hexDigest(archive))
		executable := writeExecutable(t, []byte("old"))
		service := testService(client, executable, "linux", "amd64")
		service.maxArchiveBytes = 16
		_, err := service.Update(context.Background(), "latest")
		require.Error(t, err)
		require.Contains(t, err.Error(), "exceeds maximum allowed size")
	})

	t.Run("rejects oversized extracted binary", func(t *testing.T) {
		client, _ := releaseClient(version, assetName, archive, hexDigest(archive))
		executable := writeExecutable(t, []byte("old"))
		service := testService(client, executable, "linux", "amd64")
		service.maxExtractedBinaryBytes = 128
		_, err := service.Update(context.Background(), "latest")
		require.Error(t, err)
		require.Contains(t, err.Error(), "exceeds maximum allowed size")
		content, readErr := os.ReadFile(executable)
		require.NoError(t, readErr)
		require.Equal(t, []byte("old"), content)
	})
}

func TestExtractZipBinaryRejectsNonRegularEntries(t *testing.T) {
	const version = "v1.2.3"
	assetName, binaryName, err := releaseAssetName(version, "windows", "amd64")
	require.NoError(t, err)
	expectedPath := strings.TrimSuffix(assetName, ".zip") + "/" + binaryName

	zipPath := filepath.Join(t.TempDir(), "symlink.zip")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	hdr := &zip.FileHeader{
		Name:   expectedPath,
		Method: zip.Deflate,
	}
	hdr.SetMode(os.ModeSymlink | 0o777)
	w, err := zw.CreateHeader(hdr)
	require.NoError(t, err)
	_, err = w.Write([]byte("/etc/passwd"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	require.NoError(t, os.WriteFile(zipPath, buf.Bytes(), 0o600))

	targetPath := filepath.Join(t.TempDir(), "candidate.exe")
	require.NoError(t, os.WriteFile(targetPath, nil, 0o600))

	err = extractZipBinary(zipPath, expectedPath, targetPath, 0o755, defaultMaxExtractedBinaryBytes)
	require.ErrorIs(t, err, ErrReleaseAssetMissing)
	require.Contains(t, err.Error(), "not a regular file")
}

func TestReplaceExecutableWindowsDualRenameAndRollback(t *testing.T) {
	dir := t.TempDir()
	// Include cmd metacharacters in filename to prove no cmd.exe shell invocation occurs.
	target := filepath.Join(dir, "skills-seed&%TEMP%.exe")
	candidate := filepath.Join(dir, "candidate&%PATH%.exe")
	require.NoError(t, os.WriteFile(target, []byte("old-win"), 0o755))
	require.NoError(t, os.WriteFile(candidate, []byte("new-win"), 0o755))

	deferred, err := replaceExecutableForOS("windows", target, candidate)
	require.NoError(t, err)
	require.False(t, deferred)
	got, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, []byte("new-win"), got)
	require.NoFileExists(t, candidate)

	// Rollback when candidate is missing: original target must remain intact.
	missingCandidate := filepath.Join(dir, "does-not-exist.exe")
	err = replaceExecutableWindows(target, missingCandidate)
	require.Error(t, err)
	gotAfterRollback, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, []byte("new-win"), gotAfterRollback)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestUpdateExplicitVersionUsesTagEndpoint(t *testing.T) {
	const version = "v2.0.0"
	assetName, binaryName, err := releaseAssetName(version, "linux", "amd64")
	require.NoError(t, err)
	archive := tarGzAsset(t, assetName, binaryName, []byte("new executable"))
	client, transport := releaseClient(version, assetName, archive, hexDigest(archive))

	service := testService(client, writeExecutable(t, []byte("old executable")), "linux", "amd64")
	_, err = service.Update(context.Background(), version)
	require.NoError(t, err)
	require.Equal(t, "/releases/tags/"+version, transport.requested[0])
}

func TestUpdateChecksumMismatchDoesNotReplaceExecutable(t *testing.T) {
	const version = "v1.2.3"
	assetName, binaryName, err := releaseAssetName(version, "linux", "amd64")
	require.NoError(t, err)
	archive := tarGzAsset(t, assetName, binaryName, []byte("new executable"))
	client, _ := releaseClient(version, assetName, archive, strings.Repeat("0", sha256.Size*2))

	executable := writeExecutable(t, []byte("old executable"))
	service := testService(client, executable, "linux", "amd64")

	_, err = service.Update(context.Background(), "latest")
	require.ErrorIs(t, err, ErrChecksumMismatch)
	content, readErr := os.ReadFile(executable)
	require.NoError(t, readErr)
	require.Equal(t, []byte("old executable"), content)
}

func TestUpdateMalformedArchiveDoesNotReplaceExecutable(t *testing.T) {
	const version = "v1.2.3"
	assetName, _, err := releaseAssetName(version, "linux", "amd64")
	require.NoError(t, err)
	archive := []byte("not a gzip archive")
	client, _ := releaseClient(version, assetName, archive, hexDigest(archive))

	executable := writeExecutable(t, []byte("old executable"))
	service := testService(client, executable, "linux", "amd64")

	_, err = service.Update(context.Background(), "latest")
	require.Error(t, err)
	content, readErr := os.ReadFile(executable)
	require.NoError(t, readErr)
	require.Equal(t, []byte("old executable"), content)
}

func TestUpdateRejectsUnsupportedPlatformBeforeNetworkAccess(t *testing.T) {
	service := testService(http.DefaultClient, writeExecutable(t, []byte("old executable")), "plan9", "amd64")

	_, err := service.Update(context.Background(), "latest")
	require.ErrorIs(t, err, ErrUnsupportedPlatform)
}

func TestUpdateMissingAssetDoesNotReplaceExecutable(t *testing.T) {
	client, _ := releaseClientMissingAsset("v1.2.3")

	executable := writeExecutable(t, []byte("old executable"))
	service := testService(client, executable, "linux", "amd64")

	_, err := service.Update(context.Background(), "latest")
	require.ErrorIs(t, err, ErrReleaseAssetMissing)
	content, readErr := os.ReadFile(executable)
	require.NoError(t, readErr)
	require.Equal(t, []byte("old executable"), content)
}

func TestReleaseAssetNameMatchesReleaseWorkflow(t *testing.T) {
	cases := []struct {
		name       string
		goos       string
		goarch     string
		assetName  string
		binaryName string
	}{
		{name: "darwin arm64", goos: "darwin", goarch: "arm64", assetName: "skills-seed_v1.2.3_darwin_arm64.tar.gz", binaryName: "skills-seed"},
		{name: "linux amd64", goos: "linux", goarch: "amd64", assetName: "skills-seed_v1.2.3_linux_x86_64.tar.gz", binaryName: "skills-seed"},
		{name: "windows arm64", goos: "windows", goarch: "arm64", assetName: "skills-seed_v1.2.3_windows_arm64.zip", binaryName: "skills-seed.exe"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			assetName, binaryName, err := releaseAssetName("v1.2.3", testCase.goos, testCase.goarch)
			require.NoError(t, err)
			require.Equal(t, testCase.assetName, assetName)
			require.Equal(t, testCase.binaryName, binaryName)
		})
	}
}

func testService(client *http.Client, executable, goos, goarch string) *Service {
	if client == nil {
		client = http.DefaultClient
	}
	return &Service{
		apiBaseURL: "https://example.invalid",
		httpClient: client,
		executable: func() (string, error) {
			return executable, nil
		},
		goos:   goos,
		goarch: goarch,
	}
}

func writeExecutable(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "skills-seed")
	require.NoError(t, os.WriteFile(path, content, 0o755))
	return path
}

func releaseClient(version, assetName string, archive []byte, checksum string) (*http.Client, *releaseTransport) {
	transport := &releaseTransport{
		version:   version,
		assetName: assetName,
		archive:   archive,
		checksum:  checksum,
	}
	return &http.Client{Transport: transport}, transport
}

func releaseClientMissingAsset(version string) (*http.Client, *releaseTransport) {
	transport := &releaseTransport{version: version}
	return &http.Client{Transport: transport}, transport
}

type releaseTransport struct {
	version   string
	assetName string
	archive   []byte
	checksum  string
	requested []string
}

func (t *releaseTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	t.requested = append(t.requested, request.URL.Path)
	switch request.URL.Path {
	case "/releases/latest", "/releases/tags/" + t.version:
		if t.assetName == "" {
			return newHTTPResponse(http.StatusOK, []byte(fmt.Sprintf(`{"tag_name":%q,"assets":[]}`, t.version))), nil
		}
		body := fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q}]}`,
			t.version, t.assetName, "https://example.invalid/assets/"+t.assetName, "https://example.invalid/assets/checksums.txt")
		return newHTTPResponse(http.StatusOK, []byte(body)), nil
	case "/assets/" + t.assetName:
		return newHTTPResponse(http.StatusOK, t.archive), nil
	case "/assets/checksums.txt":
		body := fmt.Sprintf("%s  %s\n", t.checksum, t.assetName)
		return newHTTPResponse(http.StatusOK, []byte(body)), nil
	default:
		return newHTTPResponse(http.StatusNotFound, []byte("not found")), nil
	}
}

func newHTTPResponse(status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:        make(http.Header),
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
	}
}

func hexDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func tarGzAsset(t *testing.T, assetName, binaryName string, content []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(gzipWriter)
	path := strings.TrimSuffix(assetName, ".tar.gz") + "/" + binaryName
	require.NoError(t, archive.WriteHeader(&tar.Header{Name: path, Mode: 0o755, Size: int64(len(content))}))
	_, err := archive.Write(content)
	require.NoError(t, err)
	require.NoError(t, archive.Close())
	require.NoError(t, gzipWriter.Close())
	return buffer.Bytes()
}

func TestExecutableModePreservesPrivacyBits(t *testing.T) {
	require.Equal(t, os.FileMode(0o700), executableMode(0o700))
	require.Equal(t, os.FileMode(0o700), executableMode(0o600))
	require.Equal(t, os.FileMode(0o750), executableMode(0o640))
	require.Equal(t, os.FileMode(0o755), executableMode(0o644))
	require.Equal(t, os.FileMode(0o755), executableMode(0o755))
	require.Equal(t, os.FileMode(0o100), executableMode(0o000))

	if runtime.GOOS != "windows" {
		target := filepath.Join(t.TempDir(), "skills-seed-bin")
		require.NoError(t, os.WriteFile(target, nil, 0o600))
		require.NoError(t, writeExtractedBinary(target, 0o700, strings.NewReader("#!/bin/sh\n"), defaultMaxExtractedBinaryBytes))
		info, err := os.Stat(target)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o700), info.Mode().Perm(), "0700 private binary must not be widened to 0711")
	}
}
