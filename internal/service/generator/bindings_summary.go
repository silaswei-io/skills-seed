package generator

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/silaswei-io/skills-seed/internal/infra/gitignore"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
)

const (
	maxBindingFileReadBytes   = 16 * 1024 * 1024 // 单文件最大读取 16 MiB，避免极端巨型生成文件耗尽内存
	maxBindingFuncsPerGroup   = 16
	maxBindingTotalFuncSigs   = 96
	maxBindingTypesPerGroup   = 12
	maxBindingTotalTypeSigs   = 60
	maxBindingConstSamples    = 6
	maxBindingConstGroups     = 24
	maxBindingCollapsedShown  = 6
	maxBindingStandaloneGroup = 12
)

type bindingsSummary struct {
	SkippedFileCount    int
	CanonicalFileCount  int
	TotalGoFileCount    int
	SkippedLineCount    int
	TotalGoLineCount    int
	TotalExportedFuncs  int
	TotalExportedTypes  int
	TotalExportedConsts int
	RepresentativeFiles []bindingRepresentativeFile
	FuncGroups          []bindingSymbolGroup
	TypeGroups          []bindingSymbolGroup
	ConstGroups         []bindingConstGroup
}

type bindingRepresentativeFile struct {
	Path              string
	Package           string
	VariantCount      int
	CollapsedVariants []string
	OmittedVariants   int
	ExportedFuncs     int
	ExportedTypes     int
	ExportedConsts    int
}

type bindingSymbolGroup struct {
	Prefix       string
	TotalCount   int
	Items        []string
	OmittedCount int
}

type bindingConstGroup struct {
	Prefix       string
	TotalCount   int
	Samples      []string
	OmittedCount int
}

func (s bindingsSummary) Empty() bool {
	return s.SkippedFileCount == 0 || s.CanonicalFileCount == 0
}

type bindingCandidateFile struct {
	relPath string
	absPath string
	lines   int
	data    []byte
}

var goArchSuffixTokens = map[string]bool{
	"amd64":    true,
	"arm64":    true,
	"386":      true,
	"arm":      true,
	"loong64":  true,
	"mips":     true,
	"mipsle":   true,
	"mips64":   true,
	"mips64le": true,
	"ppc64":    true,
	"ppc64le":  true,
	"riscv64":  true,
	"s390x":    true,
	"wasm":     true,
	"x86_64":   true,
	"x86":      true,
	"aarch64":  true,
	"i386":     true,
	"64bit":    true,
	"32bit":    true,
}

var goOSSuffixTokens = map[string]bool{
	"linux":     true,
	"darwin":    true,
	"windows":   true,
	"freebsd":   true,
	"openbsd":   true,
	"netbsd":    true,
	"dragonfly": true,
	"solaris":   true,
	"aix":       true,
	"android":   true,
	"ios":       true,
	"js":        true,
	"wasip1":    true,
	"unix":      true,
	"plan9":     true,
	"cgo":       true,
	"nocgo":     true,
}

// buildBindingsSummary 零 LLM 扫描因生成头被跳过且占项目代码主体的 Go 绑定文件，
// 按架构/平台后缀去重选取规范代表文件，并用标准库 go/parser 提取导出 API 精确计数与按前缀分组的紧凑签名摘要。
func buildBindingsSummary(projectRoot string, excludeDirs []string, locale string) bindingsSummary {
	cleanRoot := strings.TrimSpace(projectRoot)
	if cleanRoot == "" {
		return bindingsSummary{}
	}
	cleanRoot = filepath.Clean(cleanRoot)
	info, err := os.Stat(cleanRoot)
	if err != nil || !info.IsDir() {
		return bindingsSummary{}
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

	totalGoFiles := 0
	totalGoLines := 0
	skippedGoLines := 0
	skippedFiles := make([]bindingCandidateFile, 0)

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
			return nil
		}

		if !entry.Type().IsRegular() {
			return nil
		}
		if gitMatcher != nil && gitMatcher.Match(relSlash) {
			return nil
		}

		lowerName := strings.ToLower(entry.Name())
		if !strings.HasSuffix(lowerName, ".go") || strings.HasSuffix(lowerName, "_test.go") {
			return nil
		}
		if isNonBindingGeneratedGoArtifact(lowerName) {
			return nil
		}

		fi, statErr := entry.Info()
		if statErr != nil || fi.Size() > maxBindingFileReadBytes {
			return nil
		}
		data, readErr := os.ReadFile(cleanPath)
		if readErr != nil || len(data) == 0 {
			return nil
		}
		lineCount := countSourceLines(data)
		totalGoFiles++
		totalGoLines += lineCount

		if isHeaderSkippedGoBinding(cleanRoot, relSlash, data) {
			skippedGoLines += lineCount
			skippedFiles = append(skippedFiles, bindingCandidateFile{
				relPath: relSlash,
				absPath: cleanPath,
				lines:   lineCount,
				data:    data,
			})
		}
		return nil
	})

	if len(skippedFiles) == 0 {
		return bindingsSummary{}
	}
	// 当生成头跳过的 Go 文件数占主体 (>50%) 时直接触发；
	// 若仅行数占主体 (>50%) 而文件数 <=50%，须具备明确原生绑定特征（import "C" / SWIG 头 / 多架构后缀副本），
	// 防止普通 Go 业务仓因单个巨型生成文件误触发 bindings-summary.md。
	majorityByFiles := len(skippedFiles)*2 > totalGoFiles
	majorityByLines := skippedGoLines*2 > totalGoLines
	if !majorityByFiles && !(majorityByLines && hasExplicitNativeBindingSignal(skippedFiles)) {
		return bindingsSummary{}
	}

	grouped := make(map[string][]bindingCandidateFile)
	groupKeys := make([]string, 0)
	for _, cand := range skippedFiles {
		key := canonicalBindingGroupKey(cand.relPath)
		if _, exists := grouped[key]; !exists {
			groupKeys = append(groupKeys, key)
		}
		grouped[key] = append(grouped[key], cand)
	}
	sort.Strings(groupKeys)

	type exportedFuncItem struct {
		prefix    string
		signature string
	}
	type exportedTypeItem struct {
		prefix    string
		signature string
	}
	type exportedConstItem struct {
		prefix string
		name   string
	}

	seenFuncs := make(map[string]bool)
	seenTypes := make(map[string]bool)
	seenConsts := make(map[string]bool)
	allFuncs := make([]exportedFuncItem, 0)
	allTypes := make([]exportedTypeItem, 0)
	allConsts := make([]exportedConstItem, 0)

	repFiles := make([]bindingRepresentativeFile, 0, len(groupKeys))
	fset := token.NewFileSet()

	for _, key := range groupKeys {
		variants := grouped[key]
		sort.Slice(variants, func(i, j int) bool {
			si := bindingVariantPreferenceScore(variants[i].relPath)
			sj := bindingVariantPreferenceScore(variants[j].relPath)
			if si != sj {
				return si < sj
			}
			return variants[i].relPath < variants[j].relPath
		})
		rep := variants[0]

		fileAST, parseErr := parser.ParseFile(fset, rep.absPath, rep.data, 0)
		if parseErr != nil || fileAST == nil {
			continue
		}
		pkgName := ""
		if fileAST.Name != nil {
			pkgName = strings.TrimSpace(fileAST.Name.Name)
		}
		pkgDir := filepath.ToSlash(filepath.Dir(rep.relPath))
		pkgScope := pkgDir + ":" + pkgName

		fileFuncs := 0
		fileTypes := 0
		fileConsts := 0

		for _, decl := range fileAST.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Name == nil || !ast.IsExported(d.Name.Name) {
					continue
				}
				recvName := extractReceiverTypeName(d.Recv)
				identity := pkgScope + "\x00func\x00" + recvName + "\x00" + d.Name.Name
				if seenFuncs[identity] {
					continue
				}
				seenFuncs[identity] = true
				fileFuncs++

				sig := formatCompactFuncSignature(fset, d)
				prefix := recvName
				if prefix == "" {
					prefix = extractBindingSymbolPrefix(d.Name.Name)
				}
				allFuncs = append(allFuncs, exportedFuncItem{prefix: prefix, signature: sig})

			case *ast.GenDecl:
				switch d.Tok {
				case token.TYPE:
					for _, spec := range d.Specs {
						ts, ok := spec.(*ast.TypeSpec)
						if !ok || ts.Name == nil || !ast.IsExported(ts.Name.Name) {
							continue
						}
						identity := pkgScope + "\x00type\x00" + ts.Name.Name
						if seenTypes[identity] {
							continue
						}
						seenTypes[identity] = true
						fileTypes++

						sig := formatCompactTypeSignature(fset, ts)
						prefix := extractBindingSymbolPrefix(ts.Name.Name)
						allTypes = append(allTypes, exportedTypeItem{prefix: prefix, signature: sig})
					}
				case token.CONST:
					for _, spec := range d.Specs {
						vs, ok := spec.(*ast.ValueSpec)
						if !ok {
							continue
						}
						for _, ident := range vs.Names {
							if ident == nil || !ast.IsExported(ident.Name) {
								continue
							}
							identity := pkgScope + "\x00const\x00" + ident.Name
							if seenConsts[identity] {
								continue
							}
							seenConsts[identity] = true
							fileConsts++

							prefix := extractBindingSymbolPrefix(ident.Name)
							allConsts = append(allConsts, exportedConstItem{prefix: prefix, name: ident.Name})
						}
					}
				}
			}
		}

		collapsed := make([]string, 0, maxBindingCollapsedShown)
		omittedVariants := 0
		for _, v := range variants[1:] {
			if len(collapsed) < maxBindingCollapsedShown {
				collapsed = append(collapsed, v.relPath)
			} else {
				omittedVariants++
			}
		}

		repFiles = append(repFiles, bindingRepresentativeFile{
			Path:              rep.relPath,
			Package:           pkgName,
			VariantCount:      len(variants),
			CollapsedVariants: collapsed,
			OmittedVariants:   omittedVariants,
			ExportedFuncs:     fileFuncs,
			ExportedTypes:     fileTypes,
			ExportedConsts:    fileConsts,
		})
	}

	if len(repFiles) == 0 {
		return bindingsSummary{}
	}

	otherLabel := generatorText(locale, "GeneratorBindingsOtherGroup")
	if strings.TrimSpace(otherLabel) == "" || otherLabel == "GeneratorBindingsOtherGroup" {
		if isChineseLocale(locale) {
			otherLabel = "其他"
		} else {
			otherLabel = "Other"
		}
	}

	funcMap := make(map[string][]string)
	for _, item := range allFuncs {
		funcMap[item.prefix] = append(funcMap[item.prefix], item.signature)
	}
	typeMap := make(map[string][]string)
	for _, item := range allTypes {
		typeMap[item.prefix] = append(typeMap[item.prefix], item.signature)
	}
	constMap := make(map[string][]string)
	for _, item := range allConsts {
		constMap[item.prefix] = append(constMap[item.prefix], item.name)
	}

	return bindingsSummary{
		SkippedFileCount:    len(skippedFiles),
		CanonicalFileCount:  len(repFiles),
		TotalGoFileCount:    totalGoFiles,
		SkippedLineCount:    skippedGoLines,
		TotalGoLineCount:    totalGoLines,
		TotalExportedFuncs:  len(allFuncs),
		TotalExportedTypes:  len(allTypes),
		TotalExportedConsts: len(allConsts),
		RepresentativeFiles: repFiles,
		FuncGroups:          buildCompactSymbolGroups(funcMap, otherLabel, maxBindingFuncsPerGroup, maxBindingTotalFuncSigs),
		TypeGroups:          buildCompactSymbolGroups(typeMap, otherLabel, maxBindingTypesPerGroup, maxBindingTotalTypeSigs),
		ConstGroups:         buildCompactConstGroups(constMap, otherLabel, maxBindingConstSamples, maxBindingConstGroups),
	}
}

func isNonBindingGeneratedGoArtifact(lowerBase string) bool {
	for _, suffix := range []string{
		".pb.go",
		".pb.gw.go",
		"_string.go",
		"wire_gen.go",
		"_gen.go",
		".gen.go",
		"_generated.go",
		".generated.go",
		"_mock.go",
	} {
		if strings.HasSuffix(lowerBase, suffix) {
			return true
		}
	}
	return strings.HasPrefix(lowerBase, "mock_") || strings.HasPrefix(lowerBase, "zz_generated.")
}

func isHeaderSkippedGoBinding(projectRoot, relSlash string, data []byte) bool {
	return sourcecode.GeneratedFileExcludeReason(projectRoot, relSlash) == "generated source header"
}

// hasExplicitNativeBindingSignal 检测文件数占比 <=50% 但行数 >50% 的生成文件是否具备明确的原生绑定特征：
// CGO (`import "C"`)、SWIG 生成头，或跨架构/平台后缀副本。
func hasExplicitNativeBindingSignal(files []bindingCandidateFile) bool {
	if len(files) == 0 {
		return false
	}
	seenGroups := make(map[string]bool, len(files))
	for _, f := range files {
		if hasCGOOrSWIGHeaderSignal(f.data) {
			return true
		}
		if hasArchOrOSSuffix(f.relPath) {
			return true
		}
		key := canonicalBindingGroupKey(f.relPath)
		if seenGroups[key] {
			return true
		}
		seenGroups[key] = true
	}
	return false
}

func hasCGOOrSWIGHeaderSignal(data []byte) bool {
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	lower := strings.ToLower(string(sample))
	if strings.Contains(lower, "generated by swig") || strings.Contains(lower, "swig.org") || strings.Contains(lower, "c-for-go") {
		return true
	}
	return bytes.Contains(sample, []byte(`import "C"`)) || bytes.Contains(sample, []byte("\t\"C\"\n")) || bytes.Contains(sample, []byte(" \"C\"\n"))
}

func hasArchOrOSSuffix(relSlash string) bool {
	base := strings.TrimSuffix(filepath.Base(relSlash), filepath.Ext(relSlash))
	_, tags := stripTrailingArchOSSuffixes(base)
	if len(tags) > 0 {
		return true
	}
	dir := filepath.ToSlash(filepath.Dir(relSlash))
	if dir != "." && dir != "" {
		for _, seg := range strings.Split(dir, "/") {
			if isPureArchOrOSDirSegment(seg) {
				return true
			}
		}
	}
	return false
}

func countSourceLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

// stripTrailingArchOSSuffixes 从文件名主干尾部剥离标准 Go 平台/架构后缀，
// 正确处理双段复合后缀（如 x86_64）后再匹配单段后缀（如 amd64、arm64、linux、darwin）。
func stripTrailingArchOSSuffixes(stem string) (string, []string) {
	parts := strings.Split(stem, "_")
	var tags []string
	for len(parts) > 1 {
		if len(parts) >= 3 {
			pair := strings.ToLower(parts[len(parts)-2] + "_" + parts[len(parts)-1])
			if goArchSuffixTokens[pair] || goOSSuffixTokens[pair] {
				tags = append(tags, pair)
				parts = parts[:len(parts)-2]
				continue
			}
		}
		last := strings.ToLower(parts[len(parts)-1])
		if goArchSuffixTokens[last] || goOSSuffixTokens[last] {
			tags = append(tags, last)
			parts = parts[:len(parts)-1]
			continue
		}
		break
	}
	return strings.Join(parts, "_"), tags
}

// canonicalBindingGroupKey 剥离 Go 文件名与路径段中的跨架构/跨平台后缀（如 _linux_amd64、_x86_64、_arm64、_loong64），
// 将同一绑定 API 的多平台生成副本归并到同一个规范组键。
func canonicalBindingGroupKey(relSlash string) string {
	dir := filepath.ToSlash(filepath.Dir(relSlash))
	base := filepath.Base(relSlash)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	cleanStem, _ := stripTrailingArchOSSuffixes(stem)

	if dir == "." || dir == "" {
		return cleanStem + ".go"
	}
	dirSegments := strings.Split(dir, "/")
	for i, seg := range dirSegments {
		if isPureArchOrOSDirSegment(seg) {
			dirSegments[i] = "<arch>"
		}
	}
	return strings.Join(dirSegments, "/") + "/" + cleanStem + ".go"
}

func isPureArchOrOSDirSegment(seg string) bool {
	lower := strings.ToLower(strings.TrimSpace(seg))
	if lower == "" {
		return false
	}
	// 先将含下划线的复合架构名（x86_64）归一化为单 token，避免按 _ 切分成 x86 + 64。
	normalized := strings.ReplaceAll(lower, "x86_64", "amd64")
	tokens := strings.FieldsFunc(normalized, func(r rune) bool {
		return r == '_' || r == '-'
	})
	if len(tokens) == 0 {
		return false
	}
	for _, tok := range tokens {
		if !goArchSuffixTokens[tok] && !goOSSuffixTokens[tok] {
			return false
		}
	}
	return true
}

func bindingVariantPreferenceScore(relSlash string) int {
	stem := strings.TrimSuffix(filepath.Base(relSlash), filepath.Ext(relSlash))
	_, tags := stripTrailingArchOSSuffixes(stem)
	if len(tags) == 0 {
		// 检查是否位于架构子目录下
		for _, seg := range strings.Split(filepath.ToSlash(filepath.Dir(relSlash)), "/") {
			if isPureArchOrOSDirSegment(seg) {
				lower := strings.ToLower(seg)
				if strings.Contains(lower, "linux") && (strings.Contains(lower, "amd64") || strings.Contains(lower, "x86_64")) {
					return 1
				}
				if strings.Contains(lower, "amd64") || strings.Contains(lower, "x86_64") {
					return 2
				}
				if strings.Contains(lower, "arm64") || strings.Contains(lower, "aarch64") {
					return 3
				}
				return 6
			}
		}
		return 0
	}
	hasLinux := false
	hasDarwin := false
	hasAMD64 := false
	hasARM64 := false
	for _, tag := range tags {
		switch tag {
		case "linux":
			hasLinux = true
		case "darwin":
			hasDarwin = true
		case "amd64", "x86_64":
			hasAMD64 = true
		case "arm64", "aarch64":
			hasARM64 = true
		}
	}
	switch {
	case hasLinux && hasAMD64:
		return 1
	case hasAMD64 && !hasDarwin:
		return 2
	case hasLinux && hasARM64:
		return 3
	case hasARM64 && !hasDarwin:
		return 4
	case hasDarwin && (hasARM64 || hasAMD64):
		return 5
	case hasLinux:
		return 6
	default:
		return 7
	}
}

func extractReceiverTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	expr := recv.List[0].Type
	for {
		switch t := expr.(type) {
		case *ast.StarExpr:
			expr = t.X
		case *ast.IndexExpr:
			expr = t.X
		case *ast.IndexListExpr:
			expr = t.X
		case *ast.Ident:
			return t.Name
		default:
			return ""
		}
	}
}

func stripStructTagsFromAST(node ast.Node) {
	if node == nil {
		return
	}
	ast.Inspect(node, func(n ast.Node) bool {
		if field, ok := n.(*ast.Field); ok && field.Tag != nil {
			field.Tag = nil
		}
		return true
	})
}

func formatCompactFuncSignature(fset *token.FileSet, fn *ast.FuncDecl) string {
	if fn.Recv != nil {
		stripStructTagsFromAST(fn.Recv)
	}
	if fn.Type != nil {
		stripStructTagsFromAST(fn.Type)
	}
	stub := &ast.FuncDecl{
		Recv: fn.Recv,
		Name: fn.Name,
		Type: fn.Type,
	}
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, fset, stub); err != nil {
		return "func " + fn.Name.Name + "(...)"
	}
	return collapseInlineWhitespace(buf.String())
}

func formatCompactTypeSignature(fset *token.FileSet, ts *ast.TypeSpec) string {
	prefix := "type " + ts.Name.Name
	if ts.Assign.IsValid() {
		prefix += " ="
	}
	switch t := ts.Type.(type) {
	case *ast.StructType:
		return prefix + " struct"
	case *ast.InterfaceType:
		return prefix + " interface"
	default:
		if t != nil {
			stripStructTagsFromAST(t)
		}
		var buf bytes.Buffer
		if err := printer.Fprint(&buf, fset, t); err != nil {
			return prefix
		}
		rendered := collapseInlineWhitespace(buf.String())
		if len(rendered) > 64 {
			rendered = rendered[:61] + "..."
		}
		return prefix + " " + rendered
	}
}

// collapseInlineWhitespace 折叠多行签名并安全中和内嵌 Go struct tag 反引号，
// 防止渲染进单反引号 Markdown 代码段后截断代码段或将标签内路径泄漏为 Markdown 链接导致 AuditReadiness 失败。
func collapseInlineWhitespace(raw string) string {
	collapsed := strings.Join(strings.Fields(raw), " ")
	return strings.ReplaceAll(collapsed, "`", "'")
}

// extractBindingSymbolPrefix 从导出 Go 标识符提取通用前缀（优先下划线前缀如 FOO_，否则取首 CamelCase 词）。
func extractBindingSymbolPrefix(name string) string {
	if idx := strings.IndexByte(name, '_'); idx >= 1 && idx <= 16 {
		return name[:idx+1]
	}
	runes := []rune(name)
	if len(runes) == 0 {
		return name
	}
	end := 1
	for end < len(runes) {
		r := runes[end]
		if unicode.IsUpper(r) {
			// 处理连续缩写前缀（如 HTTPServer -> HTTP、RSAKey -> RSA）。
			if end+1 < len(runes) && unicode.IsLower(runes[end+1]) && end > 1 {
				break
			}
			if !unicode.IsUpper(runes[end-1]) {
				break
			}
		}
		end++
	}
	prefix := string(runes[:end])
	if prefix == "" {
		return name
	}
	return prefix
}

func buildCompactSymbolGroups(grouped map[string][]string, otherLabel string, maxPerGroup, maxTotal int) []bindingSymbolGroup {
	if len(grouped) == 0 {
		return nil
	}
	type rawGroup struct {
		prefix string
		items  []string
	}
	raws := make([]rawGroup, 0, len(grouped))
	for prefix, items := range grouped {
		sorted := append([]string(nil), items...)
		sort.Strings(sorted)
		raws = append(raws, rawGroup{prefix: prefix, items: sorted})
	}
	sort.Slice(raws, func(i, j int) bool {
		if len(raws[i].items) != len(raws[j].items) {
			return len(raws[i].items) > len(raws[j].items)
		}
		return raws[i].prefix < raws[j].prefix
	})

	// 组数较多时将尾部仅含单条目的碎片组合并为“其他”，保持摘要紧凑易读。
	if len(raws) > maxBindingStandaloneGroup {
		kept := make([]rawGroup, 0, maxBindingStandaloneGroup+1)
		var otherItems []string
		for idx, g := range raws {
			if idx < maxBindingStandaloneGroup || len(g.items) > 1 {
				kept = append(kept, g)
			} else {
				otherItems = append(otherItems, g.items...)
			}
		}
		if len(otherItems) > 0 {
			sort.Strings(otherItems)
			kept = append(kept, rawGroup{prefix: otherLabel, items: otherItems})
		}
		raws = kept
	}

	out := make([]bindingSymbolGroup, 0, len(raws))
	remaining := maxTotal
	for _, g := range raws {
		total := len(g.items)
		take := total
		if take > maxPerGroup {
			take = maxPerGroup
		}
		if take > remaining {
			take = remaining
		}
		if take < 0 {
			take = 0
		}
		shown := g.items[:take]
		remaining -= len(shown)
		out = append(out, bindingSymbolGroup{
			Prefix:       g.prefix,
			TotalCount:   total,
			Items:        shown,
			OmittedCount: total - len(shown),
		})
	}
	return out
}

func buildCompactConstGroups(grouped map[string][]string, otherLabel string, maxSamples, maxGroups int) []bindingConstGroup {
	if len(grouped) == 0 {
		return nil
	}
	type rawGroup struct {
		prefix string
		items  []string
	}
	raws := make([]rawGroup, 0, len(grouped))
	for prefix, items := range grouped {
		sorted := append([]string(nil), items...)
		sort.Strings(sorted)
		raws = append(raws, rawGroup{prefix: prefix, items: sorted})
	}
	sort.Slice(raws, func(i, j int) bool {
		if len(raws[i].items) != len(raws[j].items) {
			return len(raws[i].items) > len(raws[j].items)
		}
		return raws[i].prefix < raws[j].prefix
	})

	if len(raws) > maxGroups {
		var otherItems []string
		for _, g := range raws[maxGroups-1:] {
			otherItems = append(otherItems, g.items...)
		}
		sort.Strings(otherItems)
		raws = append(raws[:maxGroups-1], rawGroup{prefix: otherLabel, items: otherItems})
	}

	out := make([]bindingConstGroup, 0, len(raws))
	for _, g := range raws {
		total := len(g.items)
		take := total
		if take > maxSamples {
			take = maxSamples
		}
		out = append(out, bindingConstGroup{
			Prefix:       g.prefix,
			TotalCount:   total,
			Samples:      g.items[:take],
			OmittedCount: total - take,
		})
	}
	return out
}
