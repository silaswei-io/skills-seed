package generator

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/infra/gitignore"
)

const (
	maxRepoDocWalkDepth    = 4
	maxRepoTestingDocs     = 20
	maxRepoEngineeringDocs = 30
	maxRepoDocReadBytes    = 4096
	maxClaudeDocReadBytes  = 65536
)

type repoDocEntry struct {
	Path         string
	Title        string
	MissingPaths int
}

type repoDocsIndex struct {
	TestingDocs     []repoDocEntry
	EngineeringDocs []repoDocEntry
	StaleNotes      []repoDocEntry
}

func (r repoDocsIndex) Empty() bool {
	return len(r.TestingDocs) == 0 && len(r.EngineeringDocs) == 0 && len(r.StaleNotes) == 0
}

func (r repoDocsIndex) HasTestingDocs() bool {
	return len(r.TestingDocs) > 0
}

var repoDocSkippedDirs = map[string]bool{
	"node_modules":     true,
	"vendor":           true,
	"dist":             true,
	"build":            true,
	"target":           true,
	"coverage":         true,
	"out":              true,
	"bin":              true,
	"obj":              true,
	"__pycache__":      true,
	"venv":             true,
	"env":              true,
	"virtualenv":       true,
	"testdata":         true,
	"third_party":      true,
	"tmp":              true,
	"temp":             true,
	"pods":             true,
	"deriveddata":      true,
	"bower_components": true,
}

var rootTestingDocNames = map[string]bool{
	"testing.md": true,
	"test.md":    true,
	"qa.md":      true,
}

var rootEngineeringDocNames = map[string]bool{
	"readme.md":       true,
	"contributing.md": true,
	"development.md":  true,
	"dev.md":          true,
	"architecture.md": true,
	"design.md":       true,
	"deployment.md":   true,
	"deploy.md":       true,
	"operations.md":   true,
	"runbook.md":      true,
	"build.md":        true,
	"release.md":      true,
}

var testingDocDirNames = map[string]bool{
	"test":    true,
	"tests":   true,
	"testing": true,
	"e2e":     true,
	"qa":      true,
}

var engineeringDocDirNames = map[string]bool{
	"docs": true,
	"doc":  true,
}

// discoverRepoDocs 零 LLM 确定性扫描仓内已有工程/测试文档（如 docs/*.md、tests/README.md、internal/*/README.md）。
func discoverRepoDocs(projectRoot string, excludeDirs []string) repoDocsIndex {
	cleanRoot := strings.TrimSpace(projectRoot)
	if cleanRoot == "" {
		return repoDocsIndex{}
	}
	cleanRoot = filepath.Clean(cleanRoot)
	info, err := os.Stat(cleanRoot)
	if err != nil || !info.IsDir() {
		return repoDocsIndex{}
	}

	excludedRel := make(map[string]bool, len(excludeDirs))
	for _, dir := range excludeDirs {
		norm := strings.Trim(filepath.ToSlash(filepath.Clean(strings.TrimSpace(dir))), "/")
		if norm != "" && norm != "." {
			excludedRel[norm] = true
		}
	}

	var gitMatcher *gitignore.Matcher
	if _, gitErr := os.Stat(filepath.Join(cleanRoot, ".git")); gitErr == nil {
		if m, mErr := gitignore.NewMatcher(context.Background(), cleanRoot); mErr == nil {
			gitMatcher = m
		}
	}

	var testingDocs []repoDocEntry
	var engineeringDocs []repoDocEntry

	_ = filepath.WalkDir(cleanRoot, func(walkPath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		cleanPath := filepath.Clean(walkPath)
		if cleanPath == cleanRoot {
			return nil
		}
		rel, relErr := filepath.Rel(cleanRoot, cleanPath)
		if relErr != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		depth := strings.Count(relSlash, "/") + 1

		if entry.IsDir() {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || repoDocSkippedDirs[strings.ToLower(name)] {
				return filepath.SkipDir
			}
			if excludedRel[relSlash] {
				return filepath.SkipDir
			}
			if gitMatcher != nil && (gitMatcher.Match(relSlash+"/") || gitMatcher.Match(relSlash)) {
				return filepath.SkipDir
			}
			if depth > maxRepoDocWalkDepth {
				return filepath.SkipDir
			}
			return nil
		}

		if !entry.Type().IsRegular() {
			return nil
		}
		if gitMatcher != nil && gitMatcher.Match(relSlash) {
			return nil
		}

		lowerName := strings.ToLower(entry.Name())
		if !strings.HasSuffix(lowerName, ".md") {
			return nil
		}
		// 跳过指令类文件（AGENTS.md/CLAUDE.md/GEMINI.md），由权威入口/陈旧检测单独处理。
		if lowerName == "agents.md" || lowerName == "claude.md" || lowerName == "gemini.md" {
			return nil
		}

		category := classifyRepoDoc(relSlash, lowerName, depth)
		if category == "" {
			return nil
		}
		doc := repoDocEntry{
			Path:  relSlash,
			Title: extractMarkdownFirstHeading(cleanPath),
		}
		switch category {
		case "testing":
			testingDocs = append(testingDocs, doc)
		case "engineering":
			engineeringDocs = append(engineeringDocs, doc)
		}
		return nil
	})

	sortRepoDocEntries(testingDocs)
	sortRepoDocEntries(engineeringDocs)
	if len(testingDocs) > maxRepoTestingDocs {
		testingDocs = testingDocs[:maxRepoTestingDocs]
	}
	if len(engineeringDocs) > maxRepoEngineeringDocs {
		engineeringDocs = engineeringDocs[:maxRepoEngineeringDocs]
	}

	return repoDocsIndex{
		TestingDocs:     testingDocs,
		EngineeringDocs: engineeringDocs,
	}
}

func classifyRepoDoc(relSlash, lowerName string, depth int) string {
	if depth == 1 {
		if rootTestingDocNames[lowerName] {
			return "testing"
		}
		if rootEngineeringDocNames[lowerName] {
			return "engineering"
		}
		return ""
	}

	parts := strings.Split(relSlash, "/")
	topDir := strings.ToLower(parts[0])
	if testingDocDirNames[topDir] {
		return "testing"
	}
	if engineeringDocDirNames[topDir] {
		stem := strings.TrimSuffix(lowerName, ".md")
		if isTestingDocStem(stem) {
			return "testing"
		}
		return "engineering"
	}
	if lowerName == "readme.md" && depth <= maxRepoDocWalkDepth {
		parentDir := strings.ToLower(parts[len(parts)-2])
		if testingDocDirNames[parentDir] {
			return "testing"
		}
		return "engineering"
	}
	return ""
}

func isTestingDocStem(lowerStem string) bool {
	for _, kw := range []string{"test", "testing", "qa", "verify", "verification", "e2e", "benchmark", "perf"} {
		if lowerStem == kw ||
			strings.HasPrefix(lowerStem, kw+"-") ||
			strings.HasPrefix(lowerStem, kw+"_") ||
			strings.HasSuffix(lowerStem, "-"+kw) ||
			strings.HasSuffix(lowerStem, "_"+kw) ||
			strings.Contains(lowerStem, "-"+kw+"-") ||
			strings.Contains(lowerStem, "_"+kw+"_") {
			return true
		}
	}
	return false
}

func sortRepoDocEntries(entries []repoDocEntry) {
	sort.Slice(entries, func(i, j int) bool {
		di := strings.Count(entries[i].Path, "/")
		dj := strings.Count(entries[j].Path, "/")
		if di != dj {
			return di < dj
		}
		return entries[i].Path < entries[j].Path
	})
}

func extractMarkdownFirstHeading(absPath string) string {
	f, err := os.Open(absPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	buf := make([]byte, maxRepoDocReadBytes)
	n, _ := f.Read(buf)
	if n <= 0 {
		return ""
	}
	inFence := false
	for _, rawLine := range strings.Split(string(buf[:n]), "\n") {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
			continue
		}
		if inFence || line == "" {
			continue
		}
		if strings.HasPrefix(line, "# ") {
			title := strings.TrimSpace(strings.TrimPrefix(line, "# "))
			title = strings.TrimRight(title, "# ")
			if title != "" {
				return truncateRunes(title, 60)
			}
		}
	}
	return ""
}

var backtickCodeSpanRe = regexp.MustCompile("`([^`\r\n]{2,140})`")

// classifyAuthorityPaths 检查发现的权威来源路径：
// 若根目录 CLAUDE.md 引用了大量已失效的仓内相对路径（可确定性判定已过时），将其降级为历史待核对说明，
// 防止把过时根 CLAUDE.md 硬标为高于源码的权威来源。
func classifyAuthorityPaths(projectRoot string, authorityPaths []string) (active []string, staleRootDocs []repoDocEntry) {
	if len(authorityPaths) == 0 {
		return nil, nil
	}
	cleanRoot := strings.TrimSpace(projectRoot)
	active = make([]string, 0, len(authorityPaths))
	for _, raw := range authorityPaths {
		norm := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.TrimSpace(raw))), "./")
		if norm == "" || norm == "." {
			continue
		}
		if cleanRoot != "" && strings.EqualFold(norm, "CLAUDE.md") {
			if stale, missingCount := detectStaleRootClaudeDoc(cleanRoot, norm); stale {
				staleRootDocs = append(staleRootDocs, repoDocEntry{
					Path:         norm,
					Title:        extractMarkdownFirstHeading(filepath.Join(cleanRoot, filepath.FromSlash(norm))),
					MissingPaths: missingCount,
				})
				continue
			}
		}
		active = append(active, raw)
	}
	return active, staleRootDocs
}

// detectStaleRootClaudeDoc 通过校验根 CLAUDE.md 内反引号引用的仓内相对路径是否存在，
// 零 LLM 确定性识别明显落后于当前代码目录结构的过时说明文件。
func detectStaleRootClaudeDoc(projectRoot, relPath string) (bool, int) {
	absPath := filepath.Join(filepath.Clean(projectRoot), filepath.FromSlash(relPath))
	f, err := os.Open(absPath)
	if err != nil {
		return false, 0
	}
	defer f.Close()

	buf := make([]byte, maxClaudeDocReadBytes)
	n, _ := f.Read(buf)
	if n <= 0 {
		return false, 0
	}

	candidates := extractBacktickRepoPathCandidates(string(buf[:n]))
	if len(candidates) < 2 {
		return false, 0
	}

	missing := 0
	for _, rel := range candidates {
		if _, statErr := os.Stat(filepath.Join(projectRoot, filepath.FromSlash(rel))); statErr != nil {
			missing++
		}
	}
	return missing >= 2 && missing*2 >= len(candidates), missing
}

func extractBacktickRepoPathCandidates(content string) []string {
	matches := backtickCodeSpanRe.FindAllStringSubmatch(content, -1)
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		token := strings.TrimSpace(m[1])
		if !looksLikeRepoRelativePath(token) {
			continue
		}
		if colon := strings.LastIndexByte(token, ':'); colon > 0 {
			token = token[:colon]
		}
		cleaned := strings.Trim(strings.TrimPrefix(filepath.ToSlash(filepath.Clean(token)), "./"), "/")
		if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			continue
		}
		if !seen[cleaned] {
			seen[cleaned] = true
			out = append(out, cleaned)
		}
	}
	return out
}

func looksLikeRepoRelativePath(token string) bool {
	if token == "" || strings.ContainsAny(token, " \t\n\r*?[]{}<>|;&$`'\"()=") {
		return false
	}
	if strings.HasPrefix(token, "/") || strings.HasPrefix(token, "~") || strings.HasPrefix(token, "-") || strings.HasPrefix(token, ".") && !strings.HasPrefix(token, "./") {
		return false
	}
	if strings.Contains(token, "://") || strings.HasPrefix(token, "http") || strings.Contains(token, "@") {
		return false
	}
	// 必须包含路径分隔符（排除纯标识符或命令词），且排除典型 MIME/HTTP 路径占位或版本号。
	if !strings.Contains(token, "/") {
		return false
	}
	if strings.HasPrefix(token, "v1/") || strings.HasPrefix(token, "v2/") || strings.HasPrefix(token, "api/v") {
		return false
	}
	// 排除带端口号或非行号冒号的 token；允许 path/to/file.go:12 形式，先剥离尾部数字行号。
	trimmed := token
	if colon := strings.LastIndexByte(trimmed, ':'); colon > 0 {
		linePart := trimmed[colon+1:]
		allDigits := len(linePart) > 0
		for i := 0; i < len(linePart); i++ {
			if linePart[i] < '0' || linePart[i] > '9' {
				allDigits = false
				break
			}
		}
		if !allDigits {
			return false
		}
		trimmed = trimmed[:colon]
	}
	// 要求首段为常见的标识符字符，避免误把 `application/json` 等 MIME 类型当目录。
	parts := strings.Split(strings.TrimPrefix(trimmed, "./"), "/")
	if len(parts) < 2 || parts[0] == "" {
		return false
	}
	switch strings.ToLower(parts[0]) {
	case "application", "text", "image", "audio", "video", "multipart", "font", "utf-8":
		return false
	}
	return true
}
