package learncurrent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
)

var (
	// sqlMigrationFilePattern 识别常见数据库迁移框架的编号迁移文件（如 V1__init.sql、0001_init.up.sql）。
	sqlMigrationFilePattern = regexp.MustCompile(`(?i)(^v\d+__|\.(up|down)\.sql$)`)
	// sqlSnapshotFilePattern 识别日期/版本/导出快照类孤立 SQL 文件名（如 2025年1月快照.sql、app_v1.0.0.sql、db_dump_2025.sql）。
	sqlSnapshotFilePattern = regexp.MustCompile(`(?i)(20\d{2}年|[_-]v\d+\.\d+|[_-](dump|backup|bak|snapshot|export|archive)\b)`)
)

// canonicalSQLMigrationDirSegments 标识真实的数据库迁移/表结构目录（绝不误判为孤立快照）。
var canonicalSQLMigrationDirSegments = map[string]bool{
	"migration":      true,
	"migrations":     true,
	"migrate":        true,
	"sql_migration":  true,
	"sql_migrations": true,
	"schema":         true,
	"schemas":        true,
	"flyway":         true,
	"liquibase":      true,
	"alembic":        true,
	"goose":          true,
	"prisma":         true,
	"drizzle":        true,
	"ddl":            true,
	"seeds":          true,
	"seeders":        true,
	"db":             true,
}

// sqlDumpOrDocDirSegments 标识常见存放手工导出/历史快照 SQL 的目录段（仅在 0 代码/迁移引用时才判定为孤立快照）。
var sqlDumpOrDocDirSegments = map[string]bool{
	"sqls":      true,
	"docs":      true,
	"doc":       true,
	"backup":    true,
	"backups":   true,
	"archive":   true,
	"archives":  true,
	"dump":      true,
	"dumps":     true,
	"snapshot":  true,
	"snapshots": true,
}

// nodeServerDBPackages 用于判断纯 JS/TS 仓库是否具备后端数据库运行时依赖。
var nodeServerDBPackages = map[string]bool{
	"pg":              true,
	"mysql":           true,
	"mysql2":          true,
	"sqlite3":         true,
	"better-sqlite3":  true,
	"prisma":          true,
	"@prisma/client":  true,
	"typeorm":         true,
	"sequelize":       true,
	"knex":            true,
	"drizzle-orm":     true,
	"mongoose":        true,
	"mssql":           true,
	"oracledb":        true,
	"tedious":         true,
	"kysely":          true,
	"@mikro-orm/core": true,
}

// filterOrphanedHistoricalResourcesAndDemos 在零 LLM 的前置阶段通用识别并过滤两类高噪声孤立资源：
//  1. 无任何代码/迁移框架引用的孤立历史/快照 SQL 资源（如纯前端仓散落的 SQL 快照或 docs/sqls/dump 中的无引用历史脚本）；
//  2. 无核心业务引用的典型示例/演示/占位插件目录（如 examples/、samples/、demo/、plugins/hello/）。
//
// 纯示例/教程仓或存在真实外部引用时绝不触发误杀。
func filterOrphanedHistoricalResourcesAndDemos(
	root string,
	index *codegraph.Index,
	candidates []string,
	fileStats map[string]fileSymbolStats,
	existingPaths map[string]bool,
	reach *repoGraphReachability,
	filteredReasons map[string]string,
) []string {
	if len(candidates) == 0 {
		return candidates
	}

	deadFiles := make(map[string]string)

	// 1. 筛查孤立历史/快照 SQL 文件。
	var sqlCandidates []string
	for _, f := range candidates {
		if existingPaths[f] {
			continue
		}
		if strings.EqualFold(filepath.Ext(f), ".sql") {
			sqlCandidates = append(sqlCandidates, f)
		}
	}
	if len(sqlCandidates) > 0 {
		frontendNoDB := isFrontendOnlyRepoWithoutDBRuntime(root, index)
		var suspectSQL []string
		for _, f := range sqlCandidates {
			if isCanonicalMigrationSQL(f) {
				continue
			}
			if frontendNoDB || isSnapshotOrDumpSQLPath(f) {
				suspectSQL = append(suspectSQL, f)
			}
		}
		if len(suspectSQL) > 0 {
			codeRefs := loadRepoSourceTextsForRefCheck(root, index, suspectSQL)
			for _, f := range suspectSQL {
				if isSQLFileReferencedByCodeOrMigration(f, codeRefs, reach) {
					continue
				}
				deadFiles[f] = "orphaned historical/snapshot sql resource"
			}
		}
	}

	// 2. 筛查无核心业务引用的示例/演示/占位插件目录子树。
	demoRootFiles := make(map[string][]string)
	nonDemoCount := 0
	for _, f := range candidates {
		if _, alreadyDead := deadFiles[f]; alreadyDead {
			continue
		}
		if demoRoot := outermostDemoDir(f); demoRoot != "" {
			demoRootFiles[demoRoot] = append(demoRootFiles[demoRoot], f)
		} else {
			nonDemoCount++
		}
	}
	// 仅在仓库存在其他非演示候选源码时才过滤演示目录，保护纯示例/教程仓库不被清空。
	if len(demoRootFiles) > 0 && nonDemoCount > 0 {
		demoRoots := make([]string, 0, len(demoRootFiles))
		for d := range demoRootFiles {
			demoRoots = append(demoRoots, d)
		}
		sort.Strings(demoRoots)

		wiringSources := loadStrippedWiringSources(root, index, fileStats, reach, nil)
		pathAliases := loadRepoPathAliases(root)

		for _, demoDir := range demoRoots {
			files := demoRootFiles[demoDir]
			if len(files) == 0 {
				continue
			}
			if hasAnyExistingPath(files, existingPaths) {
				continue
			}
			if hasNonDemoExternalInEdge(demoDir, reach) {
				continue
			}
			parent := filepath.ToSlash(filepath.Dir(demoDir))
			if parent == "" || parent == demoDir {
				parent = "."
			}
			if isDirReferencedInWiringSources(parent, demoDir, wiringSources, pathAliases, fileStats, reach, false, false) {
				continue
			}
			for _, f := range files {
				if _, exists := deadFiles[f]; !exists {
					deadFiles[f] = "unreferenced example/demo/placeholder directory"
				}
			}
		}
	}

	if len(deadFiles) == 0 {
		return candidates
	}
	kept := make([]string, 0, len(candidates)-len(deadFiles))
	for _, f := range candidates {
		if reason, dead := deadFiles[f]; dead {
			if filteredReasons != nil {
				filteredReasons[f] = reason
			}
			continue
		}
		kept = append(kept, f)
	}
	return kept
}

func isCanonicalMigrationSQL(relPath string) bool {
	slash := strings.ToLower(filepath.ToSlash(strings.TrimSpace(relPath)))
	base := filepath.Base(slash)
	if sqlMigrationFilePattern.MatchString(base) {
		return true
	}
	dir := filepath.Dir(slash)
	if dir != "" && dir != "." {
		for _, seg := range strings.Split(dir, "/") {
			if canonicalSQLMigrationDirSegments[seg] {
				return true
			}
		}
	}
	if strings.Contains(base, "migration") || strings.Contains(base, "schema") {
		return true
	}
	return false
}

func isSnapshotOrDumpSQLPath(relPath string) bool {
	slash := strings.ToLower(filepath.ToSlash(strings.TrimSpace(relPath)))
	base := filepath.Base(slash)
	if sourcecode.HasBackupOrCopyName(base) || sqlSnapshotFilePattern.MatchString(base) {
		return true
	}
	dir := filepath.Dir(slash)
	if dir != "" && dir != "." {
		for _, seg := range strings.Split(dir, "/") {
			if sqlDumpOrDocDirSegments[seg] {
				return true
			}
		}
	}
	return false
}

func isFrontendOnlyRepoWithoutDBRuntime(root string, index *codegraph.Index) bool {
	if index == nil {
		return false
	}
	hasFrontendSignal := false
	hasBackendLang := false
	checkPath := func(raw string) {
		p := normalizeModuleRelPath(raw)
		if p == "" || sourcecode.IsProcedureSource(p) || sourcecode.IsDocument(p) {
			return
		}
		ext := strings.ToLower(filepath.Ext(p))
		switch ext {
		case ".vue", ".svelte", ".astro", ".tsx", ".jsx":
			hasFrontendSignal = true
		case ".go", ".py", ".java", ".kt", ".kts", ".rs", ".cs", ".rb", ".php", ".scala", ".c", ".cc", ".cpp":
			hasBackendLang = true
		}
		base := strings.ToLower(filepath.Base(p))
		if base == "index.html" || strings.HasPrefix(base, "vite.config.") || strings.HasPrefix(base, "webpack.config.") || strings.HasPrefix(base, "nuxt.config.") || strings.HasPrefix(base, "next.config.") {
			hasFrontendSignal = true
		}
	}
	for _, f := range index.Files {
		checkPath(f.Path)
	}
	for _, raw := range index.Unindexed {
		checkPath(raw)
	}
	if !hasFrontendSignal || hasBackendLang {
		return false
	}
	if strings.TrimSpace(root) != "" && packageJSONHasServerDBDep(root) {
		return false
	}
	return true
}

func packageJSONHasServerDBDep(root string) bool {
	resolved, err := projectpath.CanonicalWithinRoot(root, filepath.Join(root, "package.json"))
	if err != nil {
		return false
	}
	data, err := os.ReadFile(resolved)
	if err != nil || len(data) == 0 || len(data) > registryWiringFileMaxReadBytes {
		return false
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return false
	}
	for dep := range pkg.Dependencies {
		if nodeServerDBPackages[strings.ToLower(strings.TrimSpace(dep))] {
			return true
		}
	}
	for dep := range pkg.DevDependencies {
		if nodeServerDBPackages[strings.ToLower(strings.TrimSpace(dep))] {
			return true
		}
	}
	return false
}

// loadRepoSourceTextsForRefCheck 轻量读取可能引用 SQL/迁移目录的源码与配置文件，用于确认 SQL 是否真正被代码引用。
func loadRepoSourceTextsForRefCheck(root string, index *codegraph.Index, suspectSQL []string) map[string]string {
	if strings.TrimSpace(root) == "" || index == nil || len(suspectSQL) == 0 {
		return nil
	}
	suspectSet := make(map[string]bool, len(suspectSQL))
	for _, s := range suspectSQL {
		suspectSet[s] = true
	}
	out := make(map[string]string)
	const maxRefScanFiles = 400
	scanned := 0
	consider := func(rawPath string) {
		if scanned >= maxRefScanFiles {
			return
		}
		p := normalizeModuleRelPath(rawPath)
		if p == "" || suspectSet[p] || sourcecode.IsProcedureSource(p) || sourcecode.IsDocument(p) || sourcecode.DeterministicExcludeReason(p) != "" {
			return
		}
		if sourcecode.HasBackupOrCopyName(filepath.Base(p)) {
			return
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".sql" || (!isScannableWiringExt(p) && ext != ".sh" && !strings.EqualFold(filepath.Base(p), "makefile") && !strings.EqualFold(filepath.Base(p), "dockerfile")) {
			return
		}
		if _, dup := out[p]; dup {
			return
		}
		resolved, err := projectpath.CanonicalWithinRoot(root, filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			return
		}
		info, err := os.Stat(resolved)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > registryWiringFileMaxReadBytes {
			return
		}
		data, err := os.ReadFile(resolved)
		if err != nil || len(data) == 0 {
			return
		}
		scanned++
		out[p] = stripSourceComments(string(data), ext)
	}
	for _, f := range index.Files {
		consider(f.Path)
	}
	for _, raw := range index.Unindexed {
		consider(raw)
	}
	return out
}

func isSQLFileReferencedByCodeOrMigration(relSQLPath string, codeRefs map[string]string, reach *repoGraphReachability) bool {
	if reach != nil {
		for _, e := range reach.fileEdges {
			if e.dst == relSQLPath && !sourcecode.HasBackupOrCopyName(filepath.Base(e.src)) {
				return true
			}
		}
	}
	if len(codeRefs) == 0 {
		return false
	}
	base := filepath.Base(relSQLPath)
	dir := filepath.ToSlash(filepath.Dir(relSQLPath))
	for _, stripped := range codeRefs {
		if stripped == "" {
			continue
		}
		if strings.Contains(stripped, relSQLPath) || strings.Contains(stripped, base) {
			return true
		}
		if dir != "" && dir != "." && (containsPathBounded(stripped, dir+"/") || strings.Contains(stripped, "file://"+dir) || hasGoEmbedDirectiveForDir(stripped, dir)) {
			return true
		}
	}
	return false
}

func hasGoEmbedDirectiveForDir(stripped, dir string) bool {
	if !strings.Contains(stripped, "//go:embed") || dir == "" || dir == "." {
		return false
	}
	for _, line := range strings.Split(stripped, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "//go:embed") {
			continue
		}
		if containsPathBounded(trimmed, dir) || containsPathBounded(trimmed, filepath.Base(dir)) {
			return true
		}
	}
	return false
}

func outermostDemoDir(relPath string) string {
	slash := strings.Trim(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./"), "/")
	if slash == "" || slash == "." {
		return ""
	}
	parts := strings.Split(slash, "/")
	if len(parts) < 2 {
		return ""
	}
	for i := 0; i < len(parts)-1; i++ {
		if sourcecode.IsDemoOrPlaceholderSegment(parts[i]) {
			return strings.Join(parts[:i+1], "/")
		}
	}
	return ""
}

func hasAnyExistingPath(files []string, existingPaths map[string]bool) bool {
	for _, f := range files {
		if existingPaths[f] {
			return true
		}
	}
	return false
}

func hasNonDemoExternalInEdge(demoDir string, reach *repoGraphReachability) bool {
	if reach == nil || len(reach.fileEdges) == 0 {
		return false
	}
	prefix := demoDir + "/"
	inDemo := func(p string) bool {
		return filepath.ToSlash(filepath.Dir(p)) == demoDir || strings.HasPrefix(p, prefix)
	}
	for _, e := range reach.fileEdges {
		if sourcecode.HasBackupOrCopyName(filepath.Base(e.src)) {
			continue
		}
		if !inDemo(e.src) && inDemo(e.dst) && !sourcecode.IsDemoOrPlaceholderPath(e.src) {
			return true
		}
	}
	return false
}
