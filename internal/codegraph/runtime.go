package codegraph

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"
)

// Version 固定官方 SDK 和运行时版本，升级时必须验证公开接口兼容性。
const Version = "1.6.7"

// SchemaVersion 固定当前 SDK 对应的 SQLite Schema 版本，须与内置 migrations.js 的 CURRENT_SCHEMA_VERSION 一致。
const SchemaVersion = 17

// DefaultRuntime 定义默认 CodeGraph 运行时选择策略：优先复用版本与 Schema 兼容的外置运行时，否则自动回退内置运行时。
const DefaultRuntime = "auto"

// IndexDir 使用 CodeGraph 的标准本地索引目录。
const IndexDir = ".codegraph"

//go:embed assets/* bridge.cjs
var runtimeFiles embed.FS

var (
	// embeddedHomeMu 保护进程内解压目录缓存，避免 Workspace 并发扫描时重复读取与校验内嵌 runtime.zip。
	embeddedHomeMu    sync.RWMutex
	embeddedHomeCache = make(map[string]string)
)

// runtimeHome 选择官方平台包；显式环境变量仍优先于配置，供源码构建使用。
func runtimeHome(ctx context.Context, selection string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if home := os.Getenv("SKILLS_SEED_CODEGRAPH_HOME"); home != "" {
		absolute, err := filepath.Abs(home)
		if err != nil {
			return "", err
		}
		return absolute, validateRuntime(absolute)
	}
	normalized := strings.ToLower(strings.TrimSpace(selection))
	if normalized == "" {
		normalized = DefaultRuntime
	}
	if normalized != "embedded" {
		if home, err := externalRuntimeHome(); err == nil {
			return home, nil
		} else if normalized == "external" {
			return "", fmt.Errorf("external CodeGraph unavailable: %w", err)
		}
	}
	return embeddedRuntimeHome(ctx)
}

// embeddedRuntimeHome 在进程生命周期内对同一用户缓存目录只完成一次解压与完整性校验；
// 当构建期摘要已知且本地 .complete 已就绪时，零字节读取内嵌 runtime.zip。
func embeddedRuntimeHome(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if _, err := fs.Stat(runtimeFiles, "assets/runtime.zip"); err != nil {
		return "", fmt.Errorf("%w: build with make bundle or set SKILLS_SEED_CODEGRAPH_HOME to the CodeGraph %s platform package", ErrUnavailable, Version)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}

	embeddedHomeMu.RLock()
	cached := embeddedHomeCache[cache]
	embeddedHomeMu.RUnlock()
	if cached != "" {
		if _, err := os.Stat(filepath.Join(cached, ".complete")); err == nil && validateRuntime(cached) == nil {
			return cached, nil
		}
		invalidateEmbeddedHome(cache, cached)
	}

	parent := filepath.Join(cache, "skills-seed", "codegraph", Version)
	if digestBytes, err := runtimeFiles.ReadFile("assets/runtime.zip.sha256"); err == nil {
		precomputed := strings.TrimSpace(string(digestBytes))
		if len(precomputed) >= 16 {
			fastTarget := filepath.Join(parent, runtime.GOOS+"-"+runtime.GOARCH+"-"+precomputed[:16])
			if marker, err := os.ReadFile(filepath.Join(fastTarget, ".complete")); err == nil &&
				strings.TrimSpace(string(marker)) == precomputed &&
				validateRuntime(fastTarget) == nil {
				cacheEmbeddedHome(cache, fastTarget)
				return fastTarget, nil
			}
		}
	}

	payload, err := runtimeFiles.ReadFile("assets/runtime.zip")
	if err != nil {
		return "", fmt.Errorf("%w: build with make bundle or set SKILLS_SEED_CODEGRAPH_HOME to the CodeGraph %s platform package", ErrUnavailable, Version)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	target := filepath.Join(parent, runtime.GOOS+"-"+runtime.GOARCH+"-"+digest[:16])
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	lock := flock.New(target + ".lock")
	locked, err := lock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return "", err
	}
	if !locked {
		return "", ctx.Err()
	}
	defer lock.Unlock()
	if _, err := os.Stat(filepath.Join(target, ".complete")); err == nil {
		if validateRuntime(target) == nil {
			cacheEmbeddedHome(cache, target)
			return target, nil
		}
	}
	staging, err := os.MkdirTemp(parent, ".extract-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	if err := extractRuntime(ctx, payload, staging); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(staging, ".complete"), []byte(digest), 0600); err != nil {
		return "", err
	}
	// 持文件锁下先清理残留或损坏的 target 目录，再原子重命名完成自愈替换。
	if err := os.RemoveAll(target); err != nil {
		return "", err
	}
	if err := os.Rename(staging, target); err != nil {
		return "", err
	}
	if err := validateRuntime(target); err != nil {
		return "", err
	}
	cacheEmbeddedHome(cache, target)
	return target, nil
}

func cacheEmbeddedHome(cacheDir, target string) {
	embeddedHomeMu.Lock()
	embeddedHomeCache[cacheDir] = target
	embeddedHomeMu.Unlock()
}

func invalidateEmbeddedHome(cacheDir, expected string) {
	embeddedHomeMu.Lock()
	if embeddedHomeCache[cacheDir] == expected {
		delete(embeddedHomeCache, cacheDir)
	}
	embeddedHomeMu.Unlock()
}

func externalRuntimeHome() (string, error) {
	command, err := exec.LookPath("codegraph")
	if err != nil {
		return "", err
	}
	command, err = filepath.EvalSymlinks(command)
	if err != nil {
		return "", err
	}
	platform := runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		platform = "win32-" + runtime.GOARCH
	}
	if runtime.GOARCH == "amd64" {
		platform = strings.TrimSuffix(platform, "amd64") + "x64"
	}
	candidates := []string{
		filepath.Dir(filepath.Dir(command)),
		filepath.Join(filepath.Dir(command), "node_modules", "@colbymchenry", "codegraph-"+platform),
		filepath.Join(filepath.Dir(filepath.Dir(command)), "node_modules", "@colbymchenry", "codegraph-"+platform),
	}
	var compatErr error
	for _, home := range candidates {
		err := validateRuntime(home)
		if err == nil {
			return home, nil
		}
		var mismatch *runtimeCompatibilityError
		if compatErr == nil && errors.As(err, &mismatch) {
			compatErr = err
		}
	}
	if compatErr != nil {
		return "", fmt.Errorf("%s: %w", command, compatErr)
	}
	return "", fmt.Errorf("%s does not point to a usable CodeGraph platform package", command)
}

type runtimeCompatibilityError struct {
	msg string
}

func (e *runtimeCompatibilityError) Error() string {
	return e.msg
}

var currentSchemaVersionPattern = regexp.MustCompile(`CURRENT_SCHEMA_VERSION\s*=\s*(\d+)`)

func validateRuntime(home string) error {
	node := "node"
	if runtime.GOOS == "windows" {
		node += ".exe"
	}
	for _, name := range []string{node, "lib/package.json", "lib/dist/index.js", "lib/dist/db/migrations.js"} {
		if info, err := os.Stat(filepath.Join(home, filepath.FromSlash(name))); err != nil || info.IsDir() {
			return fmt.Errorf("CodeGraph runtime missing %s in %s", name, home)
		}
	}

	pkgBytes, err := os.ReadFile(filepath.Join(home, "lib", "package.json"))
	if err != nil {
		return fmt.Errorf("read CodeGraph package.json in %s: %w", home, err)
	}
	var pkgMeta struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(pkgBytes, &pkgMeta); err != nil {
		return &runtimeCompatibilityError{
			msg: fmt.Sprintf("invalid CodeGraph package.json in %s: %v", home, err),
		}
	}
	cmp, ok := compareSemver(pkgMeta.Version, Version)
	if !ok {
		return &runtimeCompatibilityError{
			msg: fmt.Sprintf("unrecognized CodeGraph runtime version %q in %s (require >= %s)", pkgMeta.Version, home, Version),
		}
	}
	if cmp < 0 {
		return &runtimeCompatibilityError{
			msg: fmt.Sprintf("CodeGraph runtime version %s in %s is older than required %s", strings.TrimSpace(pkgMeta.Version), home, Version),
		}
	}

	migrationsBytes, err := os.ReadFile(filepath.Join(home, "lib", "dist", "db", "migrations.js"))
	if err != nil {
		return fmt.Errorf("read CodeGraph migrations.js in %s: %w", home, err)
	}
	schemaVer, ok := parseRuntimeSchemaVersion(migrationsBytes)
	if !ok {
		return &runtimeCompatibilityError{
			msg: fmt.Sprintf("CodeGraph runtime in %s missing CURRENT_SCHEMA_VERSION (require schema %d)", home, SchemaVersion),
		}
	}
	if schemaVer != SchemaVersion {
		return &runtimeCompatibilityError{
			msg: fmt.Sprintf("CodeGraph runtime version %s in %s has schema %d, expected schema %d", strings.TrimSpace(pkgMeta.Version), home, schemaVer, SchemaVersion),
		}
	}
	return nil
}

func parseRuntimeSchemaVersion(migrationsJS []byte) (int, bool) {
	matches := currentSchemaVersionPattern.FindSubmatch(migrationsJS)
	if len(matches) < 2 {
		return 0, false
	}
	v, err := strconv.Atoi(string(matches[1]))
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

func compareSemver(actual, minimum string) (int, bool) {
	aParts, aPre, ok := parseSemverParts(actual)
	if !ok {
		return 0, false
	}
	mParts, mPre, ok := parseSemverParts(minimum)
	if !ok {
		return 0, false
	}
	for i := 0; i < 3; i++ {
		if aParts[i] < mParts[i] {
			return -1, true
		}
		if aParts[i] > mParts[i] {
			return 1, true
		}
	}
	// 同主次补丁号下，预发布版本（如 1.6.7-rc.1）低于正式版 1.6.7。
	if aPre != "" && mPre == "" {
		return -1, true
	}
	if aPre == "" && mPre != "" {
		return 1, true
	}
	return strings.Compare(aPre, mPre), true
}

func parseSemverParts(raw string) ([3]int, string, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if plus := strings.IndexByte(s, '+'); plus >= 0 {
		s = s[:plus]
	}
	pre := ""
	if dash := strings.IndexByte(s, '-'); dash >= 0 {
		pre = s[dash+1:]
		s = s[:dash]
	}
	fields := strings.Split(s, ".")
	if len(fields) != 3 {
		return [3]int{}, "", false
	}
	var out [3]int
	for i, field := range fields {
		if field == "" {
			return [3]int{}, "", false
		}
		n, err := strconv.Atoi(field)
		if err != nil || n < 0 {
			return [3]int{}, "", false
		}
		out[i] = n
	}
	return out, pre, true
}

func extractRuntime(ctx context.Context, payload []byte, target string) error {
	archive, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		return err
	}
	for _, entry := range archive.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := strings.TrimSuffix(entry.Name, "/")
		if name == "" {
			continue
		}
		if !filepath.IsLocal(name) || strings.Contains(name, "\\") || entry.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe CodeGraph archive entry: %s", entry.Name)
		}
		path := filepath.Join(target, filepath.FromSlash(name))
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := extractRuntimeFile(entry, path); err != nil {
			return err
		}
	}
	return nil
}

func extractRuntimeFile(entry *zip.File, path string) error {
	input, err := entry.Open()
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, entry.Mode().Perm()|0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// ErrUnavailable 表示构建产物缺少内嵌运行时。
var ErrUnavailable = errors.New("embedded CodeGraph runtime unavailable")
