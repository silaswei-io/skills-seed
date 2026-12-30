package knowledge

import (
	"fmt"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

// maxClaimLocations 限制概要断言展示的证据位置数量，避免 reference 首页过长。
const maxClaimLocations = 4

type Claim struct {
	Title           string
	Text            string
	Usage           string
	Strength        ClaimStrength
	Category        domain.Category
	OperationalRisk bool
	Confidence      float64
	Frequency       int
	EvidenceCount   int
	Source          domain.Source
	Scope           string
	Locations       []string
	BadExample      string
}

type ClaimGroup struct {
	Title       string
	Description string
	Claims      []Claim
}

func ClaimGroups(patterns []domain.Pattern, locale string) []ClaimGroup {
	if len(patterns) == 0 {
		return nil
	}
	groups := []ClaimGroup{
		{Title: i18n.GetForLocale(locale, "KnowledgePolicyGroupRuleTitle"), Description: i18n.GetForLocale(locale, "KnowledgePolicyGroupRuleDescription")},
		{Title: i18n.GetForLocale(locale, "KnowledgePolicyGroupSolutionTitle"), Description: i18n.GetForLocale(locale, "KnowledgePolicyGroupSolutionDescription")},
		{Title: i18n.GetForLocale(locale, "KnowledgePolicyGroupObservationTitle"), Description: i18n.GetForLocale(locale, "KnowledgePolicyGroupObservationDescription")},
	}
	for _, pattern := range patterns {
		item := ClaimFromPattern(pattern, locale)
		groups[strengthIndex(item.Strength)].Claims = append(groups[strengthIndex(item.Strength)].Claims, item)
	}
	result := make([]ClaimGroup, 0, len(groups))
	for _, group := range groups {
		if len(group.Claims) == 0 {
			continue
		}
		sort.SliceStable(group.Claims, func(i, j int) bool {
			left := group.Claims[i]
			right := group.Claims[j]
			if left.Confidence != right.Confidence {
				return left.Confidence > right.Confidence
			}
			if left.Frequency != right.Frequency {
				return left.Frequency > right.Frequency
			}
			if left.EvidenceCount != right.EvidenceCount {
				return left.EvidenceCount > right.EvidenceCount
			}
			return left.Title < right.Title
		})
		result = append(result, group)
	}
	return result
}

func ClaimFromPattern(pattern domain.Pattern, locale string) Claim {
	decision := EvaluatePatternClaim(pattern)
	text := claimText(pattern)
	badExample := ""
	if pattern.AllowsHardConstraint() {
		badExample = strings.TrimSpace(pattern.BadExample)
	}
	return Claim{
		Title:           strings.TrimSpace(pattern.Name),
		Text:            text,
		Usage:           usage(decision.Strength, locale),
		Strength:        decision.Strength,
		Category:        pattern.Category,
		OperationalRisk: pattern.HighRiskOperational(),
		Confidence:      pattern.Confidence,
		Frequency:       pattern.Frequency,
		EvidenceCount:   PatternEvidenceCount(pattern),
		Source:          pattern.Source,
		Scope:           scope(pattern),
		Locations:       locations(pattern, text),
		BadExample:      badExample,
	}
}

func claimText(pattern domain.Pattern) string {
	return DisplayPatternText(pattern)
}

func usage(strength ClaimStrength, locale string) string {
	switch strength {
	case ClaimStrengthRule:
		return i18n.GetForLocale(locale, "KnowledgeClaimUsageRule")
	case ClaimStrengthSolution:
		return i18n.GetForLocale(locale, "KnowledgeClaimUsageSolution")
	default:
		return i18n.GetForLocale(locale, "KnowledgeClaimUsageObservation")
	}
}

func scope(pattern domain.Pattern) string {
	if value := strings.TrimSpace(pattern.ScopePath); value != "" {
		return value
	}
	if pattern.BusinessMethod != nil {
		if value := strings.TrimSpace(pattern.BusinessMethod.DisplayLocation()); value != "" {
			return value
		}
	}
	for _, location := range pattern.EvidenceLocations {
		if value := strings.TrimSpace(location.DisplayLocation()); value != "" {
			return value
		}
	}
	return ""
}

type claimLocationEntry struct {
	location    string
	normLoc     string
	normFile    string
	hasLine     bool
	symbol      string
	normSym     string
	description string
}

func locations(pattern domain.Pattern, patternText string) []string {
	entries := make([]claimLocationEntry, 0, maxClaimLocations)
	indexByKey := make(map[string]int, maxClaimLocations)
	trimmedPatternText := strings.TrimSpace(patternText)

	add := func(rawLocation, rawSymbol, rawDescription string) {
		loc, normLoc, normFile, hasLine := normalizeClaimLocation(rawLocation)
		if normLoc == "" {
			return
		}
		sym := strings.TrimSpace(rawSymbol)
		normSym := strings.ToLower(sym)
		desc := effectiveClaimLocationDescription(rawDescription, trimmedPatternText)
		key := normLoc + "\x00" + normSym

		if idx, exists := indexByKey[key]; exists {
			if entries[idx].description == "" && desc != "" {
				entries[idx].description = desc
			}
			return
		}
		// 同文件同非空符号在一条带行号、一条无行号（Line == 0）时，合并升级为带行号条目并保留有效描述。
		if normSym != "" && normFile != "" {
			for i := range entries {
				if entries[i].normFile != normFile || entries[i].normSym != normSym {
					continue
				}
				if entries[i].hasLine && !hasLine {
					if entries[i].description == "" && desc != "" {
						entries[i].description = desc
					}
					return
				}
				if !entries[i].hasLine && hasLine {
					delete(indexByKey, entries[i].normLoc+"\x00"+entries[i].normSym)
					entries[i].location = loc
					entries[i].normLoc = normLoc
					entries[i].hasLine = true
					entries[i].symbol = sym
					if entries[i].description == "" && desc != "" {
						entries[i].description = desc
					}
					indexByKey[key] = i
					return
				}
			}
		}
		// 若新条目无符号且无描述，而相同位置（或同文件）已有具名符号条目，避免再输出一条裸位置重复项。
		if normSym == "" && desc == "" {
			for i := range entries {
				if (entries[i].normLoc == normLoc || (!hasLine && entries[i].normFile == normFile && normFile != "")) && entries[i].normSym != "" {
					return
				}
			}
		}
		// 若相同位置此前仅记录了无符号裸条目，而当前条目提供了具体符号，则原地升级该槽位。
		if normSym != "" {
			if bareIdx, hasBare := indexByKey[normLoc+"\x00"]; hasBare && entries[bareIdx].description == "" {
				delete(indexByKey, normLoc+"\x00")
				entries[bareIdx].location = loc
				entries[bareIdx].normLoc = normLoc
				entries[bareIdx].normFile = normFile
				entries[bareIdx].hasLine = hasLine
				entries[bareIdx].symbol = sym
				entries[bareIdx].normSym = normSym
				if desc != "" {
					entries[bareIdx].description = desc
				}
				indexByKey[key] = bareIdx
				return
			}
		}
		if len(entries) >= maxClaimLocations {
			return
		}
		indexByKey[key] = len(entries)
		entries = append(entries, claimLocationEntry{
			location:    loc,
			normLoc:     normLoc,
			normFile:    normFile,
			hasLine:     hasLine,
			symbol:      sym,
			normSym:     normSym,
			description: desc,
		})
	}

	if pattern.BusinessMethod != nil {
		add(pattern.BusinessMethod.DisplayLocation(), pattern.BusinessMethod.Name, pattern.BusinessMethod.Description)
	}
	for _, location := range pattern.EvidenceLocations {
		add(location.DisplayLocation(), location.Symbol, location.Description)
	}

	result := make([]string, 0, len(entries))
	for _, entry := range entries {
		result = append(result, evidenceLabel(entry.location, entry.symbol, entry.description))
	}
	return result
}

func normalizeClaimLocation(raw string) (display string, key string, fileKey string, hasLine bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", "", false
	}
	display = trimmed
	if cleaned := pathx.CleanEvidenceLocation(trimmed); cleaned != "" {
		display = cleaned
	}
	key = strings.ToLower(display)
	if cleanedFile := pathx.CleanEvidenceLocationPath(trimmed); cleanedFile != "" {
		fileKey = strings.ToLower(cleanedFile)
	} else {
		fileKey = key
	}
	hasLine = key != fileKey && strings.HasPrefix(key, fileKey+":")
	return display, key, fileKey, hasLine
}

func effectiveClaimLocationDescription(rawDescription, patternText string) string {
	desc := strings.TrimSpace(rawDescription)
	if desc == "" {
		return ""
	}
	if patternText != "" && strings.EqualFold(desc, patternText) {
		return ""
	}
	return desc
}

func evidenceLabel(location, symbol, description string) string {
	location = strings.TrimSpace(location)
	symbol = strings.TrimSpace(symbol)
	description = strings.TrimSpace(description)
	if symbol == "" && description == "" {
		return location
	}
	if description == "" {
		return fmt.Sprintf("%s - %s", location, symbol)
	}
	if symbol == "" {
		return fmt.Sprintf("%s - %s", location, description)
	}
	return fmt.Sprintf("%s - %s: %s", location, symbol, description)
}

func strengthIndex(strength ClaimStrength) int {
	switch strength {
	case ClaimStrengthRule:
		return 0
	case ClaimStrengthSolution:
		return 1
	default:
		return 2
	}
}
