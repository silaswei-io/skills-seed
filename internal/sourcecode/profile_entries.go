package sourcecode

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/domain"
)

type symbolFile struct {
	path    string
	symbols []Symbol
}

// Verifier 使用已解析符号目录校验领域对象中的源码事实。
type Verifier struct {
	files map[string]symbolFile
}

// NewVerifier 创建不负责文件读取和 parser 选择的源码事实校验器。
func NewVerifier(catalog Catalog) *Verifier {
	files := make(map[string]symbolFile, len(catalog))
	for path, symbols := range catalog {
		path = normalizeReferencePath(path)
		if path != "" {
			files[path] = symbolFile{path: path, symbols: symbols}
		}
	}
	return &Verifier{files: files}
}

// VerifyUtilities 校验工具函数的符号身份，并以源码事实替换 AI 字段。
func (v *Verifier) VerifyUtilities(values []domain.UtilityFunction) []domain.UtilityFunction {
	verified := make([]domain.UtilityFunction, 0, len(values))
	for _, value := range values {
		file, line, ok := v.load(value.File)
		if !ok {
			continue
		}
		symbol, ok := findCallable(file.symbols, line, value.Name)
		if !ok || !IsEligibleBusinessMethodSymbol(file.path, symbol) {
			continue
		}
		value.Name = symbol.Name
		value.File = displayLocation(file.path, symbol.Line)
		value.Signature = symbol.Signature
		value.Description = ""
		value.Usage = ""
		verified = append(verified, value)
	}
	return verified
}

// VerifyEvidenceLocations 保留能由结构化符号目录确认的位置（剔除 Go func main/init 进程入口），
// 并对无 AST 符号的声明式/模板文件承接经 line±3 词元窗口确认的零符号锚点，防止渲染阶段高流失裁剪。
func (v *Verifier) VerifyEvidenceLocations(values []domain.PatternEvidenceLocation) []domain.PatternEvidenceLocation {
	verified := make([]domain.PatternEvidenceLocation, 0, len(values))
	for _, value := range values {
		file, line, ok := v.load(value.DisplayLocation())
		if !ok {
			continue
		}
		if HasStructuredSymbols(file.symbols) {
			symbol, ok := FindSymbol(file.symbols, value.Symbol, value.Kind, line)
			if !ok || IsGoProcessEntrypointSymbol(file.path, symbol) {
				continue
			}
			verified = append(verified, domain.PatternEvidenceLocation{
				Path:       file.path,
				Line:       symbol.Line,
				Symbol:     symbol.Name,
				Kind:       symbol.Kind,
				Confidence: 1,
			})
			continue
		}
		anchor, ok := findZeroSymbolAnchor(file.symbols, value.Symbol, value.Kind, line)
		if !ok {
			continue
		}
		verified = append(verified, domain.PatternEvidenceLocation{
			Path:       file.path,
			Line:       anchor.Line,
			Symbol:     anchor.Name,
			Kind:       anchor.Kind,
			Confidence: 1,
		})
	}
	return verified
}

func findZeroSymbolAnchor(symbols []Symbol, name, kind string, line int) (Symbol, bool) {
	wanted := strings.TrimSpace(name)
	if wanted == "" {
		return Symbol{}, false
	}
	wantedKind := strings.ToLower(strings.TrimSpace(kind))
	var match Symbol
	found := false
	for _, sym := range symbols {
		if !sym.ZeroSymbolAnchor {
			continue
		}
		if strings.TrimSpace(sym.Name) != wanted {
			continue
		}
		symKind := strings.ToLower(strings.TrimSpace(sym.Kind))
		if wantedKind != "" && symKind != "" && wantedKind != symKind && !compatibleKind(wantedKind, symKind) {
			continue
		}
		if line > 0 && lineDistance(sym.Line, line) > zeroSymbolTokenWindowRadius {
			continue
		}
		if !found || (line > 0 && lineDistance(sym.Line, line) < lineDistance(match.Line, line)) {
			match = sym
			found = true
		}
	}
	return match, found
}

// VerifyBusinessMethods 校验能力入口的符号身份，并以源码事实替换 AI 字段。
func (v *Verifier) VerifyBusinessMethods(values []domain.BusinessMethod) []domain.BusinessMethod {
	verified := make([]domain.BusinessMethod, 0, len(values))
	now := time.Now()
	for _, value := range values {
		file, line, ok := v.load(value.DisplayLocation())
		if !ok {
			continue
		}
		symbol, ok := findCallable(file.symbols, line, value.Name)
		if !ok || !IsEligibleBusinessMethodSymbol(file.path, symbol) {
			continue
		}
		location := displayLocation(file.path, symbol.Line)
		value.Name = symbol.Name
		value.Function = symbol.Signature
		// 签名和位置由 AST 事实覆盖；语义契约来自同一次源码分析，保留给生成阶段做完整性准入。
		value.Description = strings.TrimSpace(value.Description)
		value.Usage = strings.TrimSpace(value.Usage)
		value.Prerequisites = strings.TrimSpace(value.Prerequisites)
		value.Returns = strings.TrimSpace(value.Returns)
		value.Type = strings.TrimSpace(value.Type)
		value.CodeLocation = domain.CodeLocation{
			HistoricalLocation: location,
			CurrentLocation:    location,
			Status:             domain.CodeLocationStatusValid,
			Confidence:         1,
			VerifiedAt:         now,
			CreatedAt:          now,
			UpdatedAt:          now,
			Snapshot: &domain.SymbolSnapshot{
				Kind:      symbol.Kind,
				Name:      symbol.Name,
				Signature: symbol.Signature,
			},
		}
		verified = append(verified, value)
	}
	return verified
}

// CatalogSymbols 返回指定项目相对路径下已解析的全部真实结构化符号（不含零符号窗口锚点，保持声明式裸文件证据语义）。
func (v *Verifier) CatalogSymbols(path string) []Symbol {
	if v == nil {
		return nil
	}
	file, ok := v.files[normalizeReferencePath(path)]
	if !ok {
		return nil
	}
	if !HasStructuredSymbols(file.symbols) {
		return nil
	}
	out := make([]Symbol, 0, len(file.symbols))
	for _, sym := range file.symbols {
		if !sym.ZeroSymbolAnchor {
			out = append(out, sym)
		}
	}
	return out
}

func (v *Verifier) load(location string) (symbolFile, int, bool) {
	path, line := splitLocation(location)
	path = normalizeReferencePath(path)
	if path == "" {
		return symbolFile{}, 0, false
	}
	file, ok := v.files[path]
	if !ok {
		return symbolFile{}, 0, false
	}
	return file, line, len(file.symbols) > 0
}

func findCallable(symbols []Symbol, line int, name string) (Symbol, bool) {
	name = simpleSymbolName(name)
	if name == "" {
		return Symbol{}, false
	}
	return FindSymbol(symbols, name, "function", line)
}

func splitLocation(location string) (string, int) {
	location = strings.TrimSpace(filepath.ToSlash(location))
	if location == "" {
		return "", 0
	}
	colon := strings.LastIndex(location, ":")
	if colon < 0 {
		return location, 0
	}
	line, err := strconv.Atoi(location[colon+1:])
	if err != nil || line <= 0 {
		return location, 0
	}
	return location[:colon], line
}

func displayLocation(path string, line int) string {
	if line <= 0 {
		return path
	}
	return path + ":" + strconv.Itoa(line)
}
