package generator

import (
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

// businessMethodIdentityKey 返回能力入口的规范化唯一键（位置 + 符号名）。
func businessMethodIdentityKey(method domain.BusinessMethod) string {
	loc, _, _ := normalizeBusinessMethodLocation(method.DisplayLocation())
	return strings.ToLower(loc) + "\x00" + strings.ToLower(strings.TrimSpace(method.Name))
}

func normalizeBusinessMethodLocation(raw string) (cleanLoc string, cleanFile string, hasLine bool) {
	loc := strings.TrimSpace(raw)
	if cleaned := pathx.CleanEvidenceLocation(loc); cleaned != "" {
		loc = cleaned
	}
	file := pathx.CleanEvidenceLocationPath(loc)
	if file == "" {
		file = loc
	}
	return loc, file, !strings.EqualFold(loc, file) && strings.HasPrefix(strings.ToLower(loc), strings.ToLower(file)+":")
}

// reviewedBusinessMethods 将有效模式中的能力入口并入索引，优先采用当前证据审查结果；
// 同文件同非空符号在一条带行号、一条无行号时合并保留带行号条目。
func reviewedBusinessMethods(profileMethods []domain.BusinessMethod, patterns []domain.Pattern) []domain.BusinessMethod {
	methods := make([]domain.BusinessMethod, 0, len(profileMethods)+len(patterns))
	seenExact := make(map[string]bool)
	indexByFileSym := make(map[string]int)
	hasLineAt := make([]bool, 0, len(profileMethods)+len(patterns))

	add := func(method domain.BusinessMethod) {
		if !domain.IsRouteableBusinessMethod(method) || !domain.IsUsableBusinessMethod(&method) {
			return
		}
		cleanLoc, cleanFile, hasLine := normalizeBusinessMethodLocation(method.DisplayLocation())
		lowerSym := strings.ToLower(strings.TrimSpace(method.Name))
		exactKey := strings.ToLower(cleanLoc) + "\x00" + lowerSym
		if seenExact[exactKey] {
			return
		}
		if cleanFile != "" && lowerSym != "" {
			fileSymKey := strings.ToLower(cleanFile) + "\x00" + lowerSym
			if existingIdx, exists := indexByFileSym[fileSymKey]; exists {
				if hasLineAt[existingIdx] && !hasLine {
					return
				}
				if !hasLineAt[existingIdx] && hasLine {
					methods[existingIdx] = method
					hasLineAt[existingIdx] = true
					seenExact[exactKey] = true
					return
				}
			} else {
				indexByFileSym[fileSymKey] = len(methods)
			}
		}
		seenExact[exactKey] = true
		methods = append(methods, method)
		hasLineAt = append(hasLineAt, hasLine)
	}
	for _, pattern := range patterns {
		if pattern.BusinessMethod != nil {
			add(*pattern.BusinessMethod)
		}
	}
	for _, method := range profileMethods {
		add(method)
	}
	return methods
}
