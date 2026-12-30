package repositoryscope

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScopeClassifiesKnowledgeBoundaries(t *testing.T) {
	scope := New([]string{".*", "vendor/**", "node_modules/**", "build/**", "private/**"})

	tests := []struct {
		path  string
		class PathClass
	}{
		{path: "internal/service/app.go", class: PathClassProject},
		{path: ".skills-seed/cache/state.json", class: PathClassExcluded},
		{path: "vendor/example/module.go", class: PathClassExcluded},
		{path: ".test/quality/cache/go-mod/dependency/go.mod", class: PathClassExcluded},
		{path: "build/generated.go", class: PathClassExcluded},
		{path: "private/config.go", class: PathClassExcluded},
	}

	for _, tt := range tests {
		require.Equal(t, tt.class, scope.Classify(tt.path), tt.path)
		require.Equal(t, tt.class == PathClassProject, scope.AllowsKnowledge(tt.path), tt.path)
	}
}

func TestMatchExcludedSupportsConfiguredPatterns(t *testing.T) {
	patterns := []string{
		".*",
		"vendor/**",
		"node_modules/**",
		"dist/**",
		"coverage/**",
		"*.log",
		"*.tar.gz",
		"*.png",
	}

	for _, path := range []string{
		".env",
		".github/workflows/ci.yml",
		".cursor/rules/codegraph.mdc",
		"pkg/.cache/state.json",
		"vendor/mod/file.go",
		"node_modules/pkg/index.ts",
		"dist/app.js",
		"coverage/index.html",
		"logs/app.log",
		"tmp/archive.tar.gz",
		"assets/logo.png",
	} {
		require.True(t, matchExcluded(path, patterns), path)
	}

	require.False(t, matchExcluded("internal/service/user.go", patterns))
	require.True(t, matchExcluded("logs/app.log", []string{"*.log"}))
	require.True(t, matchExcluded("tmp/archive.tar.gz", []string{"*.tar.gz"}))
	require.False(t, matchExcluded("logs/app.txt", []string{"*.log"}))
}

// P1-16: **/<dir>/** 嵌套目录本身裁剪 + 单/多段 **/pattern 强制路径段边界防误杀
func TestP116NestedDirPruningAndPathSegmentBoundaries(t *testing.T) {
	// 1) **/<dir>/** 必须命中嵌套目录自身（供 WalkDir SkipDir 裁剪）及目录内文件，但不得误杀后缀相似目录。
	require.True(t, matchPattern(".next", "**/.next/**"))
	require.True(t, matchPattern("apps/web/.next", "**/.next/**"))
	require.True(t, matchPattern("apps/web/.next/static/chunk.js", "**/.next/**"))
	require.False(t, matchPattern("apps/web/my.next", "**/.next/**"))
	require.False(t, matchPattern("apps/web/.next-cache/a.js", "**/.next/**"))

	require.True(t, matchPattern("services/api/.venv", "**/.venv/**"))
	require.True(t, matchPattern("sub/.git", "**/.git/**"))

	// 2) 单段 **/pattern 强制路径段边界：**/out 不得误杀 internal/layout，**/foo.go 不得误杀 pkg/barfoo.go。
	require.True(t, matchPattern("out", "**/out"))
	require.True(t, matchPattern("internal/out", "**/out"))
	require.False(t, matchPattern("internal/layout", "**/out"))
	require.False(t, matchPattern("internal/stdout", "**/out"))

	require.True(t, matchPattern("foo.go", "**/foo.go"))
	require.True(t, matchPattern("pkg/foo.go", "**/foo.go"))
	require.False(t, matchPattern("pkg/barfoo.go", "**/foo.go"))

	// 3) 多段 **/a/b 与通配符段强制路径段边界。
	require.True(t, matchPattern("sub/out", "**/sub/out"))
	require.True(t, matchPattern("a/sub/out", "**/sub/out"))
	require.False(t, matchPattern("a/mysub/out", "**/sub/out"))
	require.False(t, matchPattern("a/sub/layout", "**/sub/out"))

	require.True(t, matchPattern("a/gen/order.pb.go", "**/gen/*.pb.go"))
	require.False(t, matchPattern("a/mygen/order.pb.go", "**/gen/*.pb.go"))
}
