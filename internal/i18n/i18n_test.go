package i18n

import (
	"regexp"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInit(t *testing.T) {
	tests := []struct {
		name    string
		lang    string
		wantErr bool
	}{
		{"zh-CN", "zh-CN", false},
		{"en-US", "en-US", false},
		{"empty defaults to zh-CN", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Init(tt.lang)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestGet(t *testing.T) {
	err := Init("zh-CN")
	assert.NoError(t, err)

	tests := []struct {
		name      string
		key       string
		wantEmpty bool
	}{
		{"existing key", "RootShort", false},
		{"another existing key", "LearnLocalIndex", false},
		{"non-existing key returns key itself", "NonExistingKey12345", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Get(tt.key)
			if tt.wantEmpty {
				assert.Empty(t, result)
			} else {
				assert.NotEmpty(t, result)
			}
		})
	}
}

func TestGetEnglish(t *testing.T) {
	err := Init("en-US")
	assert.NoError(t, err)

	result := Get("RootShort")
	assert.NotEmpty(t, result)
}

func TestGetForLocaleDoesNotMutateGlobalLocale(t *testing.T) {
	err := Init("zh-CN")
	assert.NoError(t, err)

	assert.Equal(t, "Help about any command", GetForLocale("en-US", "CobraHelpShort"))
	assert.Equal(t, "查看命令帮助", Get("CobraHelpShort"))
}

func TestActiveLocalesHaveMatchingKeys(t *testing.T) {
	load := func(path string) map[string]map[string]string {
		data, err := localeFS.ReadFile(path)
		require.NoError(t, err)
		messages := make(map[string]map[string]string)
		require.NoError(t, unmarshalToml(data, &messages))
		return messages
	}

	english := load("locales/active.en-US.toml")
	chinese := load("locales/active.zh-CN.toml")
	require.Len(t, english, len(chinese))
	placeholderPattern := regexp.MustCompile(`\{\{[^}]+\}\}`)
	for key, enEntry := range english {
		zhEntry, ok := chinese[key]
		require.True(t, ok, "missing zh-CN translation for %s", key)
		enPlaceholders := placeholderPattern.FindAllString(enEntry["other"], -1)
		zhPlaceholders := placeholderPattern.FindAllString(zhEntry["other"], -1)
		sort.Strings(enPlaceholders)
		sort.Strings(zhPlaceholders)
		require.Equal(t, enPlaceholders, zhPlaceholders, "placeholder mismatch for i18n key %s", key)
	}
}

func TestGetWithoutInit(t *testing.T) {
	// 未初始化时应自动初始化并返回结果
	// 重置 localizer 为 nil 模拟未初始化
	// 但因为包级别变量，无法轻易重置，所以只测试 Get 能正常返回
	result := Get("RootShort")
	assert.NotEmpty(t, result)
}

func TestGetWithParams(t *testing.T) {
	err := Init("zh-CN")
	assert.NoError(t, err)

	result := GetWithParams("RootShort", map[string]interface{}{
		"count": 5,
	})
	assert.NotEmpty(t, result)
}

func TestGetWithParamsNonExisting(t *testing.T) {
	err := Init("zh-CN")
	assert.NoError(t, err)

	result := GetWithParams("NonExistingKey99999", map[string]interface{}{
		"name": "test",
	})
	assert.Equal(t, "NonExistingKey99999", result)
}

func TestLearningSummariesDistinguishCandidatesFromNormalizedWrites(t *testing.T) {
	params := map[string]interface{}{
		"Projects":        1,
		"ChangedProjects": 1,
		"Changed":         39,
		"Deleted":         0,
		"Skipped":         0,
		"Patterns":        5,
		"Saved":           7,
		"Retired":         0,
		"Duration":        "5s",
	}
	keys := []string{
		"SyncLearnCompleted",
		"SyncWorkspaceLearnCompleted",
	}

	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			chinese := GetForLocaleWithParams(LocaleChinese, key, params)
			require.Contains(t, chinese, "发现候选模式 5 个")
			require.Contains(t, chinese, "规范化写入 7 个")

			english := GetForLocaleWithParams(LocaleEnglish, key, params)
			require.Contains(t, english, "5 candidate patterns found")
			require.Contains(t, english, "7 normalized patterns written")
		})
	}

	analysisParams := map[string]interface{}{"PatternsCount": 5}
	require.Contains(t, GetForLocaleWithParams(LocaleChinese, "LearnCurrentResult", analysisParams), "审查后候选模式数: 5")
	require.Contains(t, GetForLocaleWithParams(LocaleEnglish, "LearnCurrentResult", analysisParams), "candidate patterns after review: 5")
}

func TestEnglishPluralsAndModuleUnitWording(t *testing.T) {
	require.Equal(t, "... 1 more file omitted", GetForLocaleWithParams(LocaleEnglish, "SyncDryRunMoreFiles", map[string]interface{}{"Count": 1}))
	require.Equal(t, "... 3 more files omitted", GetForLocaleWithParams(LocaleEnglish, "SyncDryRunMoreFiles", map[string]interface{}{"Count": 3}))

	require.Equal(t, "pkg/auth (1 file)", GetForLocaleWithParams(LocaleEnglish, "SyncDryRunSemanticModuleLine", map[string]interface{}{"Path": "pkg/auth", "Count": 1}))
	require.Equal(t, "pkg/auth (4 files)", GetForLocaleWithParams(LocaleEnglish, "SyncDryRunSemanticModuleLine", map[string]interface{}{"Path": "pkg/auth", "Count": 4}))

	require.Equal(t, "Child project (1)", GetForLocaleWithParams(LocaleEnglish, "StatusWorkspaceProjectsHeader", map[string]interface{}{"Count": 1}))
	require.Equal(t, "Child projects (3)", GetForLocaleWithParams(LocaleEnglish, "StatusWorkspaceProjectsHeader", map[string]interface{}{"Count": 3}))

	// 验证 LearnLocalSupplementDetail 与 LearnLocalPending 单位均为“模块”而非“文件”。
	detailZh := GetForLocaleWithParams(LocaleChinese, "LearnLocalSupplementDetail", map[string]interface{}{"Batch": 2, "TotalBatches": 4, "Completed": 3, "Total": 8})
	require.Contains(t, detailZh, "候选模块")
	require.NotContains(t, detailZh, "候选文件")

	detailEn := GetForLocaleWithParams(LocaleEnglish, "LearnLocalSupplementDetail", map[string]interface{}{"Batch": 2, "TotalBatches": 4, "Completed": 3, "Total": 8})
	require.Contains(t, detailEn, "candidate modules")
	require.NotContains(t, detailEn, "candidate files")

	pendingZh := GetForLocaleWithParams(LocaleChinese, "LearnLocalPending", map[string]interface{}{"Count": 2, "Path": "p.json", "Reason": "timeout"})
	require.Contains(t, pendingZh, "候选模块")
	require.NotContains(t, pendingZh, "候选文件")

	pendingEnOne := GetForLocaleWithParams(LocaleEnglish, "LearnLocalPending", map[string]interface{}{"Count": 1, "Path": "p.json", "Reason": "timeout"})
	require.Contains(t, pendingEnOne, "1 candidate module")
	pendingEnMany := GetForLocaleWithParams(LocaleEnglish, "LearnLocalPending", map[string]interface{}{"Count": 2, "Path": "p.json", "Reason": "timeout"})
	require.Contains(t, pendingEnMany, "2 candidate modules")

	// 验证 CodeGraph 隔离 worktree 回退提示中英文及单复数一致性。
	fbOneEn := GetForLocaleWithParams(LocaleEnglish, "CodeGraphWorktreeFallbackNoticeDirty", map[string]interface{}{"MainRoot": "/main", "Count": 1, "RefreshCmd": "skills-seed sync"})
	require.Contains(t, fbOneEn, "1 uncommitted change")
	require.NotContains(t, fbOneEn, "1 uncommitted changes")
	fbManyEn := GetForLocaleWithParams(LocaleEnglish, "CodeGraphWorktreeFallbackNoticeDirty", map[string]interface{}{"MainRoot": "/main", "Count": 3, "RefreshCmd": "skills-seed sync"})
	require.Contains(t, fbManyEn, "3 uncommitted changes")
	fbZh := GetForLocaleWithParams(LocaleChinese, "CodeGraphWorktreeFallbackNoticeDivergedAndDirty", map[string]interface{}{"MainRoot": "/main", "Count": 2, "RefreshCmd": "skills-seed sync"})
	require.Contains(t, fbZh, "已只读回退至主仓索引")
	require.Contains(t, fbZh, "HEAD 已分叉")
	require.Contains(t, fbZh, "2 处未提交变更")
	require.Contains(t, fbZh, "skills-seed sync")
}
