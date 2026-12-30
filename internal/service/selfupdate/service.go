// Package selfupdate 从官方发布资产更新当前 Skills Seed 可执行文件。
package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/metadata"
)

const (
	// defaultAPIBaseURL 是官方发布元数据的 GitHub API 地址。
	defaultAPIBaseURL = "https://api.github.com/repos/silaswei-io/skills-seed"
	// checksumAssetName 是每个发布必须提供的 SHA-256 校验文件名。
	checksumAssetName = "checksums.txt"
	// latestVersion 是 GitHub Releases 最新稳定版本的选择标记。
	latestVersion = "latest"
	// defaultHTTPTimeout 限制一次自更新请求，避免不可达网络无限等待。
	defaultHTTPTimeout = 2 * time.Minute
	// defaultMaxMetadataBytes 限制 GitHub Release 元数据响应大小。
	defaultMaxMetadataBytes int64 = 4 << 20
	// defaultMaxChecksumBytes 限制 checksums.txt 响应大小。
	defaultMaxChecksumBytes int64 = 1 << 20
	// defaultMaxArchiveBytes 限制单次发布归档下载大小。
	defaultMaxArchiveBytes int64 = 512 << 20
	// defaultMaxExtractedBinaryBytes 限制解压后单二进制大小，防压缩炸弹。
	defaultMaxExtractedBinaryBytes int64 = 512 << 20
)

var (
	// ErrUnsupportedPlatform 表示当前发布流程没有对应平台资产。
	ErrUnsupportedPlatform = errors.New("unsupported update platform")
	// ErrReleaseAssetMissing 表示目标发布缺少必需资产。
	ErrReleaseAssetMissing = errors.New("release asset is missing")
	// ErrChecksumMismatch 表示下载资产未通过发布校验和验证。
	ErrChecksumMismatch = errors.New("release asset checksum mismatch")
)

// Result 描述一次成功更新的目标版本和二进制位置。
type Result struct {
	Version         string
	ExecutablePath  string
	RestartRequired bool
}

// Stage 表示自更新流程中可展示的稳定阶段。
type Stage string

const (
	// StageResolveRelease 查询目标版本和对应发布资产。
	StageResolveRelease Stage = "resolve-release"
	// StageDownloadAsset 下载当前平台的发布资产。
	StageDownloadAsset Stage = "download-asset"
	// StageVerifyAsset 下载校验和并验证发布资产。
	StageVerifyAsset Stage = "verify-asset"
	// StageInstallAsset 解压并替换当前可执行文件。
	StageInstallAsset Stage = "install-asset"
)

// ProgressEvent 描述自更新阶段及下载进度。
type ProgressEvent struct {
	Stage      Stage
	Downloaded int64
	Total      int64
}

// ProgressReporter 接收自更新进度；nil 表示调用方不需要进度。
type ProgressReporter func(ProgressEvent)

// Service 下载、校验并替换当前可执行文件。
type Service struct {
	apiBaseURL              string
	httpClient              *http.Client
	executable              func() (string, error)
	goos                    string
	goarch                  string
	maxMetadataBytes        int64
	maxChecksumBytes        int64
	maxArchiveBytes         int64
	maxExtractedBinaryBytes int64
}

// New 创建使用官方 GitHub Releases API 的更新服务。
func New() *Service {
	return &Service{
		apiBaseURL: defaultAPIBaseURL,
		httpClient: &http.Client{
			Timeout:       defaultHTTPTimeout,
			CheckRedirect: checkHTTPSRedirect,
		},
		executable: os.Executable,
		goos:       runtime.GOOS,
		goarch:     runtime.GOARCH,
	}
}

// Update 将当前 CLI 更新到 latest 或指定发布版本。
func (s *Service) Update(ctx context.Context, version string) (Result, error) {
	return s.UpdateWithProgress(ctx, version, nil)
}

// UpdateWithProgress 将当前 CLI 更新到 latest 或指定发布版本，并报告阶段变化。
func (s *Service) UpdateWithProgress(ctx context.Context, version string, report ProgressReporter) (Result, error) {
	if s == nil {
		return Result{}, errors.New("update service is unavailable")
	}
	if _, err := releasePlatform(s.goos, s.goarch); err != nil {
		return Result{}, err
	}
	version = strings.TrimSpace(version)
	if version == "" {
		version = latestVersion
	}

	reportStage(report, ProgressEvent{Stage: StageResolveRelease})
	release, err := s.loadRelease(ctx, version)
	if err != nil {
		return Result{}, err
	}
	assetName, binaryName, err := releaseAssetName(release.TagName, s.goos, s.goarch)
	if err != nil {
		return Result{}, err
	}
	asset, ok := release.asset(assetName)
	if !ok {
		return Result{}, fmt.Errorf("%w: %s", ErrReleaseAssetMissing, assetName)
	}
	checksums, ok := release.asset(checksumAssetName)
	if !ok {
		return Result{}, fmt.Errorf("%w: %s", ErrReleaseAssetMissing, checksumAssetName)
	}

	executablePath, err := s.executablePath()
	if err != nil {
		return Result{}, err
	}
	restartRequired, err := s.install(ctx, executablePath, asset, checksums, assetName, binaryName, report)
	if err != nil {
		return Result{}, err
	}

	return Result{
		Version:         release.TagName,
		ExecutablePath:  executablePath,
		RestartRequired: restartRequired,
	}, nil
}

type release struct {
	TagName string         `json:"tag_name"`
	Assets  []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

func (r release) asset(name string) (releaseAsset, bool) {
	for _, asset := range r.Assets {
		if asset.Name == name && strings.TrimSpace(asset.URL) != "" {
			return asset, true
		}
	}
	return releaseAsset{}, false
}

func (s *Service) loadRelease(ctx context.Context, version string) (release, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(s.apiBaseURL), "/")
	if baseURL == "" {
		return release{}, errors.New("release API URL is empty")
	}
	path := "/releases/latest"
	if version != latestVersion {
		path = "/releases/tags/" + url.PathEscape(version)
	}
	releaseURL := baseURL + path
	if err := validateHTTPSURL(releaseURL); err != nil {
		return release{}, fmt.Errorf("load release: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL, nil)
	if err != nil {
		return release{}, fmt.Errorf("create release request: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "skills-seed/"+metadata.ProgramVersion)
	response, err := s.client().Do(request)
	if err != nil {
		return release{}, fmt.Errorf("load release: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return release{}, fmt.Errorf("load release: unexpected HTTP status %s", response.Status)
	}

	data, err := readAllWithLimit(response.Body, s.metadataLimit())
	if err != nil {
		return release{}, fmt.Errorf("read release metadata: %w", err)
	}
	var value release
	if err := json.Unmarshal(data, &value); err != nil {
		return release{}, fmt.Errorf("decode release metadata: %w", err)
	}
	value.TagName = strings.TrimSpace(value.TagName)
	if value.TagName == "" {
		return release{}, errors.New("release metadata has no tag name")
	}
	return value, nil
}

func (s *Service) install(ctx context.Context, executablePath string, asset, checksums releaseAsset, assetName, binaryName string, report ProgressReporter) (bool, error) {
	executableInfo, err := os.Stat(executablePath)
	if err != nil {
		return false, fmt.Errorf("inspect current executable: %w", err)
	}
	directory := filepath.Dir(executablePath)
	archiveFile, err := os.CreateTemp(directory, ".skills-seed-update-*.archive")
	if err != nil {
		return false, fmt.Errorf("create update archive: %w", err)
	}
	archivePath := archiveFile.Name()
	archiveFile.Close()
	defer os.Remove(archivePath)

	reportStage(report, ProgressEvent{Stage: StageDownloadAsset})
	digest, err := s.downloadTo(ctx, asset.URL, archivePath, report)
	if err != nil {
		return false, fmt.Errorf("download %s: %w", assetName, err)
	}
	reportStage(report, ProgressEvent{Stage: StageVerifyAsset})
	checksumData, err := s.download(ctx, checksums.URL)
	if err != nil {
		return false, fmt.Errorf("download %s: %w", checksumAssetName, err)
	}
	expectedDigest, err := checksumForAsset(checksumData, assetName)
	if err != nil {
		return false, err
	}
	if !strings.EqualFold(digest, expectedDigest) {
		return false, fmt.Errorf("%w: %s", ErrChecksumMismatch, assetName)
	}

	candidate, err := os.CreateTemp(directory, ".skills-seed-update-*")
	if err != nil {
		return false, fmt.Errorf("create update candidate: %w", err)
	}
	candidatePath := candidate.Name()
	if err := candidate.Close(); err != nil {
		os.Remove(candidatePath)
		return false, fmt.Errorf("close update candidate: %w", err)
	}
	cleanupCandidate := true
	defer func() {
		if cleanupCandidate {
			_ = os.Remove(candidatePath)
		}
	}()

	reportStage(report, ProgressEvent{Stage: StageInstallAsset})
	if err := extractBinaryWithLimit(archivePath, assetName, binaryName, candidatePath, executableInfo.Mode().Perm(), s.extractedBinaryLimit()); err != nil {
		return false, err
	}
	replacementDeferred, err := replaceExecutable(executablePath, candidatePath)
	if err != nil {
		return false, fmt.Errorf("replace current executable: %w", err)
	}
	if replacementDeferred {
		cleanupCandidate = false
	}
	return replacementDeferred, nil
}

func reportStage(report ProgressReporter, event ProgressEvent) {
	if report != nil {
		report(event)
	}
}

func (s *Service) executablePath() (string, error) {
	path, err := s.executable()
	if err != nil {
		return "", fmt.Errorf("locate current executable: %w", err)
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("current executable path is empty")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("resolve current executable: %w", err)
	}
	return resolved, nil
}

func (s *Service) client() *http.Client {
	base := s.httpClient
	if base == nil {
		base = &http.Client{Timeout: defaultHTTPTimeout}
	}
	cloned := *base
	prevCheck := base.CheckRedirect
	cloned.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := checkHTTPSRedirect(req, via); err != nil {
			return err
		}
		if prevCheck != nil {
			return prevCheck(req, via)
		}
		return nil
	}
	return &cloned
}

func (s *Service) metadataLimit() int64 {
	if s != nil && s.maxMetadataBytes > 0 {
		return s.maxMetadataBytes
	}
	return defaultMaxMetadataBytes
}

func (s *Service) checksumLimit() int64 {
	if s != nil && s.maxChecksumBytes > 0 {
		return s.maxChecksumBytes
	}
	return defaultMaxChecksumBytes
}

func (s *Service) archiveLimit() int64 {
	if s != nil && s.maxArchiveBytes > 0 {
		return s.maxArchiveBytes
	}
	return defaultMaxArchiveBytes
}

func (s *Service) extractedBinaryLimit() int64 {
	if s != nil && s.maxExtractedBinaryBytes > 0 {
		return s.maxExtractedBinaryBytes
	}
	return defaultMaxExtractedBinaryBytes
}

func validateHTTPSURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("update URL is empty")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid update URL %q: %w", trimmed, err)
	}
	if !strings.EqualFold(parsed.Scheme, "https") || strings.TrimSpace(parsed.Host) == "" {
		return fmt.Errorf("update URL must use https: %q", trimmed)
	}
	return nil
}

func checkHTTPSRedirect(req *http.Request, via []*http.Request) error {
	if req == nil || req.URL == nil {
		return errors.New("redirect target is missing")
	}
	if err := validateHTTPSURL(req.URL.String()); err != nil {
		return fmt.Errorf("redirect blocked: %w", err)
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}

func readAllWithLimit(reader io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, errors.New("invalid read size limit")
	}
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response exceeds maximum allowed size of %d bytes", limit)
	}
	return data, nil
}

func copyWithLimit(dst io.Writer, src io.Reader, limit int64) (int64, error) {
	if limit <= 0 {
		return 0, errors.New("invalid copy size limit")
	}
	written, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return written, err
	}
	if written > limit {
		return written, fmt.Errorf("content exceeds maximum allowed size of %d bytes", limit)
	}
	return written, nil
}

func (s *Service) download(ctx context.Context, assetURL string) ([]byte, error) {
	if err := validateHTTPSURL(assetURL); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return nil, err
	}
	response, err := s.client().Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("unexpected HTTP status %s", response.Status)
	}
	return readAllWithLimit(response.Body, s.checksumLimit())
}

func (s *Service) downloadTo(ctx context.Context, assetURL, path string, report ProgressReporter) (string, error) {
	if err := validateHTTPSURL(assetURL); err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return "", err
	}
	response, err := s.client().Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("unexpected HTTP status %s", response.Status)
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	var downloaded int64
	lastReportAt := time.Time{}
	lastReportedBytes := int64(0)
	notifyProgress := func(force bool) {
		if report == nil {
			return
		}
		now := time.Now()
		if !force && !lastReportAt.IsZero() && now.Sub(lastReportAt) < 100*time.Millisecond && downloaded-lastReportedBytes < 32*1024 {
			return
		}
		lastReportAt = now
		lastReportedBytes = downloaded
		report(ProgressEvent{Stage: StageDownloadAsset, Downloaded: downloaded, Total: response.ContentLength})
	}
	notifyProgress(false)
	reader := progressReader{reader: response.Body, onRead: func(size int) {
		downloaded += int64(size)
		notifyProgress(false)
	}}
	if _, err := copyWithLimit(io.MultiWriter(file, hash), reader, s.archiveLimit()); err != nil {
		_ = file.Close()
		return "", err
	}
	notifyProgress(true)
	if err := file.Close(); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

type progressReader struct {
	reader io.Reader
	onRead func(int)
}

func (r progressReader) Read(buffer []byte) (int, error) {
	size, err := r.reader.Read(buffer)
	if size > 0 && r.onRead != nil {
		r.onRead(size)
	}
	return size, err
}

func releaseAssetName(version, goos, goarch string) (string, string, error) {
	platform, err := releasePlatform(goos, goarch)
	if err != nil {
		return "", "", err
	}
	return fmt.Sprintf("skills-seed_%s_%s_%s%s", version, goos, platform.arch, platform.extension), platform.binaryName, nil
}

type releasePlatformInfo struct {
	arch       string
	extension  string
	binaryName string
}

func releasePlatform(goos, goarch string) (releasePlatformInfo, error) {
	arch, ok := releaseArch(goarch)
	if !ok {
		return releasePlatformInfo{}, fmt.Errorf("%w: %s/%s", ErrUnsupportedPlatform, goos, goarch)
	}
	platform := releasePlatformInfo{arch: arch}
	switch goos {
	case "darwin", "linux":
		platform.extension = ".tar.gz"
		platform.binaryName = "skills-seed"
	case "windows":
		platform.extension = ".zip"
		platform.binaryName = "skills-seed.exe"
	default:
		return releasePlatformInfo{}, fmt.Errorf("%w: %s/%s", ErrUnsupportedPlatform, goos, goarch)
	}
	return platform, nil
}

func releaseArch(goarch string) (string, bool) {
	switch goarch {
	case "amd64":
		return "x86_64", true
	case "arm64":
		return "arm64", true
	default:
		return "", false
	}
}

func checksumForAsset(data []byte, assetName string) (string, error) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || filepath.Base(fields[len(fields)-1]) != assetName {
			continue
		}
		digest := strings.ToLower(strings.TrimSpace(fields[0]))
		if len(digest) != sha256.Size*2 {
			break
		}
		if _, err := hex.DecodeString(digest); err == nil {
			return digest, nil
		}
		break
	}
	return "", fmt.Errorf("%w: %s", ErrReleaseAssetMissing, assetName)
}

func extractBinaryWithLimit(archivePath, assetName, binaryName, targetPath string, mode os.FileMode, maxBytes int64) error {
	root := strings.TrimSuffix(strings.TrimSuffix(assetName, ".tar.gz"), ".zip")
	expectedPath := root + "/" + binaryName
	if strings.HasSuffix(assetName, ".tar.gz") {
		return extractTarGzBinary(archivePath, expectedPath, targetPath, mode, maxBytes)
	}
	if strings.HasSuffix(assetName, ".zip") {
		return extractZipBinary(archivePath, expectedPath, targetPath, mode, maxBytes)
	}
	return fmt.Errorf("%w: archive format for %s", ErrReleaseAssetMissing, assetName)
}

func extractTarGzBinary(archivePath, expectedPath, targetPath string, mode os.FileMode, maxBytes int64) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer reader.Close()
	archive := tar.NewReader(reader)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if header.Name != expectedPath {
			continue
		}
		if header.Typeflag != tar.TypeReg {
			return fmt.Errorf("%w: %s is not a regular file", ErrReleaseAssetMissing, expectedPath)
		}
		return writeExtractedBinary(targetPath, mode, archive, maxBytes)
	}
	return fmt.Errorf("%w: %s", ErrReleaseAssetMissing, expectedPath)
}

func extractZipBinary(archivePath, expectedPath, targetPath string, mode os.FileMode, maxBytes int64) error {
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer archive.Close()
	for _, entry := range archive.File {
		if entry.Name != expectedPath {
			continue
		}
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("%w: %s is not a regular file", ErrReleaseAssetMissing, expectedPath)
		}
		reader, err := entry.Open()
		if err != nil {
			return err
		}
		defer reader.Close()
		return writeExtractedBinary(targetPath, mode, reader, maxBytes)
	}
	return fmt.Errorf("%w: %s", ErrReleaseAssetMissing, expectedPath)
}

func executableMode(mode os.FileMode) os.FileMode {
	perm := mode.Perm()
	// 仅对已有读权限位补对应执行位，始终保底 owner 执行位 0o100，不放宽 0700 私有二进制权限。
	execBits := os.FileMode(0o100)
	if perm&0o040 != 0 {
		execBits |= 0o010
	}
	if perm&0o004 != 0 {
		execBits |= 0o001
	}
	return perm | execBits
}

func writeExtractedBinary(path string, mode os.FileMode, reader io.Reader, maxBytes int64) error {
	targetMode := executableMode(mode)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, targetMode)
	if err != nil {
		return err
	}
	if _, err := copyWithLimit(file, reader, maxBytes); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Chmod(targetMode); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func replaceExecutable(target, candidate string) (bool, error) {
	return replaceExecutableForOS(runtime.GOOS, target, candidate)
}

func replaceExecutableForOS(goos, target, candidate string) (bool, error) {
	if goos != "windows" {
		return false, os.Rename(candidate, target)
	}
	if err := replaceExecutableWindows(target, candidate); err != nil {
		return false, err
	}
	return false, nil
}

func replaceExecutableWindows(target, candidate string) error {
	backupPath := target + ".old"
	if err := os.Remove(backupPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove stale backup executable: %w", err)
	}
	if err := os.Rename(target, backupPath); err != nil {
		return fmt.Errorf("move current executable to backup: %w", err)
	}
	if err := os.Rename(candidate, target); err != nil {
		if rollbackErr := os.Rename(backupPath, target); rollbackErr != nil {
			return fmt.Errorf("replace executable: %w (rollback failed: %v)", err, rollbackErr)
		}
		return fmt.Errorf("replace executable: %w", err)
	}
	_ = os.Remove(backupPath)
	return nil
}
