package generator

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/boltdb"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestLocalKnowledgeDropsChangedEvidenceWithoutChangingBaseline(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	cfg, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "en-US")
	require.NoError(t, err)
	repo, err := boltdb.NewPatternRepository(filepath.Join(t.TempDir(), "store.db"))
	require.NoError(t, err)
	defer repo.Close()
	source := filepath.Join(root, "main.go")
	require.NoError(t, os.WriteFile(source, []byte("package sample\nconst Limit = 10\n"), 0600))
	changes, err := fileanalysis.PrepareCurrentChanges(ctx, repo, cfg, root, root, domain.FileAnalysisScope{}, nil)
	require.NoError(t, err)
	require.NoError(t, fileanalysis.CommitCurrentChanges(ctx, repo, changes))
	pattern := domain.NewPattern("limit", "Limit", domain.CategoryBusiness)
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "main.go"}}
	service := NewGeneratorService(repo, repo, nil, skills.NewLoader("en-US"), cfg, nil, nil)
	_, patterns, err := service.localKnowledge(ctx, root, nil, []domain.Pattern{*pattern})
	require.NoError(t, err)
	require.Len(t, patterns, 1)
	require.NoError(t, os.WriteFile(source, []byte("package sample\nconst Limit = 20\n"), 0600))
	_, patterns, err = service.localKnowledge(ctx, root, nil, []domain.Pattern{*pattern})
	require.NoError(t, err)
	require.Empty(t, patterns)
	pending, err := fileanalysis.PrepareCurrentChanges(ctx, repo, cfg, root, root, domain.FileAnalysisScope{}, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"main.go"}, pending.AddedOrModified)
}

func TestLocalGenerationWithoutProfile(t *testing.T) {
	if _, err := os.Stat("../../../internal/codegraph/assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the SDK integration test")
	}
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			cfg, err := config.NewRepository(filepath.Join(root, ".skills-seed"), locale)
			require.NoError(t, err)
			value := cfg.Get()
			value.Project.RootPath = root
			value.Project.Name = "sample"
			require.NoError(t, cfg.Update(value))
			require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package sample\nfunc SharedClient() {}\n"), 0600))
			service := NewGeneratorService(&mocks.MockPatternRepository{}, nil, nil, skills.NewLoader(locale), cfg, nil, nil)
			output := filepath.Join(root, ".agents/skills/sample-dev")
			require.NoError(t, service.GenerateSkills(context.Background(), output))
			entry, err := os.ReadFile(filepath.Join(output, "SKILL.md"))
			require.NoError(t, err)
			require.Contains(t, string(entry), "skills-seed codegraph query")
			require.NotContains(t, string(entry), "**最后更新**: -")
			require.NotContains(t, string(entry), "**Last updated**: -")
			require.NotContains(t, string(entry), "references/code-navigation.md")
			require.NotContains(t, string(entry), "references/project-overview.md")
			require.NotContains(t, string(entry), "references/project-spec.md")
			require.NoFileExists(t, filepath.Join(output, "references/code-navigation.md"))
			require.NoFileExists(t, filepath.Join(output, "references/project-overview.md"))
			require.NoFileExists(t, filepath.Join(output, "references/project-spec.md"))
			require.NoFileExists(t, filepath.Join(output, "references/capabilities.md"))
			require.NoDirExists(t, filepath.Join(output, "references/capabilities"))
			assertNoBrokenMarkdownLinks(t, output)
			pages, err := filepath.Glob(filepath.Join(output, "references/code-navigation/*.md"))
			require.NoError(t, err)
			require.Empty(t, pages)
		})
	}
}

func TestLocalCapabilityLinksReviewedSemanticDetail(t *testing.T) {
	if _, err := os.Stat("../../../internal/codegraph/assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the SDK integration test")
	}
	root := t.TempDir()
	path := "sm9.go"
	require.NoError(t, os.WriteFile(filepath.Join(root, path), []byte("package crypto\nfunc EncryptSM9(key, data []byte) ([]byte, error) { return data, nil }\n"), 0600))
	hash, err := sourcecode.EvidenceDigest(root, path)
	require.NoError(t, err)
	pattern := domain.NewPattern("sm9-encryption", "SM9 encryption", domain.CategoryUtils)
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: path, Line: 2, ContentHash: hash}}
	pattern.BusinessMethod = &domain.BusinessMethod{
		Name: "EncryptSM9", CodeLocation: domain.CodeLocation{CurrentLocation: "sm9.go:2"},
		Function:    "func EncryptSM9(key, data []byte) ([]byte, error)",
		Description: "Encrypts data using SM9.", Usage: "SM9 encryption requests",
		Prerequisites: "SM9 key", Returns: "ciphertext or error", Type: "common",
	}
	cfg, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	value := cfg.Get()
	value.Project.RootPath = root
	value.Project.Name = "crypto"
	require.NoError(t, cfg.Update(value))
	service := NewGeneratorService(&mocks.MockPatternRepository{GetAllFn: func(context.Context) ([]domain.Pattern, error) {
		return []domain.Pattern{*pattern}, nil
	}}, nil, nil, skills.NewLoader("zh-CN"), cfg, nil, nil)
	output := filepath.Join(root, ".agents/skills/crypto-dev")
	require.NoError(t, service.GenerateSkills(context.Background(), output))
	skillDoc := readGeneratedFile(t, output, "SKILL.md")
	require.Contains(t, skillDoc, "EncryptSM9")
	require.Contains(t, skillDoc, "sm9.go:2")
	require.Contains(t, skillDoc, "skills-seed codegraph query")
	// 单条能力入口契约体量不足独立成页，无损内联至 SKILL.md，不生成微文件。
	require.Contains(t, skillDoc, "func EncryptSM9(key, data []byte) ([]byte, error)")
	require.NoFileExists(t, filepath.Join(output, "references", "reference.md"))
	require.NoFileExists(t, filepath.Join(output, "references", "code-navigation.md"))
	require.NoFileExists(t, filepath.Join(output, "references", "business-methods.md"))
	require.NoDirExists(t, filepath.Join(output, "references", "business-methods"))
	require.NoFileExists(t, filepath.Join(output, "references", "capabilities.md"))
	assertNoBrokenMarkdownLinks(t, output)
}

func TestGenerateSkillsReusesPrecomputedScanAndRetainsStaleSignaturePatterns(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	cfg, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "en-US")
	require.NoError(t, err)
	val := cfg.Get()
	val.Project.RootPath = root
	val.Project.Name = "reuse-demo"
	val.CodeGraph.Runtime = "external" // 若触发重复 CodeGraph 扫描会直接失败，借此验证复用生效。
	require.NoError(t, cfg.Update(val))

	sourcePath := filepath.Join(root, "service.go")
	require.NoError(t, os.WriteFile(sourcePath, []byte("package demo\nfunc Run() { _ = 2 }\n"), 0o600))

	repo, err := boltdb.NewPatternRepository(filepath.Join(t.TempDir(), "store.db"))
	require.NoError(t, err)
	defer repo.Close()

	// 模拟签名未变时被标为 stale 的旧模式（其历史 ContentHash 与当前文件体不同）。
	stalePattern := domain.NewPattern("run-policy", "Run policy", domain.CategoryBusiness)
	stalePattern.Status = domain.PatternStatusStale
	stalePattern.StaleReason = "source modified without exported signature change"
	stalePattern.SetDescription("Run enforces execution boundary")
	stalePattern.SetRule("Inspect Run before modifying behavior")
	stalePattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "service.go", Line: 2, ContentHash: "old-body-hash"}}
	require.NoError(t, repo.Save(ctx, stalePattern))

	precomputedIndex := &codegraph.Index{
		Files: []codegraph.File{{Path: "service.go", Language: "go", Hash: "new-hash"}},
		Nodes: []codegraph.Node{{ID: "run", Name: "Run", Kind: "function", Path: "service.go", Line: 2, EndLine: 2, Exported: true}},
	}
	precomputedChanges := &fileanalysis.FileChanges{
		PreviousAnalyzedCount: 1,
		Unchanged:             []string{"service.go"},
	}

	service := NewGeneratorService(repo, repo, nil, skills.NewLoader("en-US"), cfg, nil, nil)
	output := filepath.Join(root, ".agents", "skills", "reuse-demo-dev")
	require.NoError(t, service.GenerateSkillsWithOptions(ctx, output, GenerateOptions{
		NavigationIndex: precomputedIndex,
		NavigationHash:  "precomputed-nav-hash",
		FileChanges:     precomputedChanges,
	}))

	// 复用生效且旧 stale 知识被保留投影到扁平 SKILL.md（不再生成 modules/*.md 碎片）。
	skillDoc := readGeneratedFile(t, output, "SKILL.md")
	require.Contains(t, skillDoc, "Run policy")
	require.Contains(t, skillDoc, "Run enforces execution boundary")
	require.NoDirExists(t, filepath.Join(output, "references", "modules"))
	assertNoBrokenMarkdownLinks(t, output)
}

func TestKnowledgeUpdatedAtFallback(t *testing.T) {
	got := knowledgeUpdatedAt(nil, nil)
	require.NotEqual(t, "-", got)
	_, err := time.Parse("2006-01-02 15:04:05", got)
	require.NoError(t, err)

	profile := &domain.ProjectProfile{GeneratedAt: "2026-05-19 12:00:00"}
	require.Equal(t, "2026-05-19 12:00:00", knowledgeUpdatedAt(profile, nil))

	ts := time.Date(2026, 6, 1, 8, 30, 0, 0, time.UTC)
	pattern := domain.Pattern{UpdatedAt: ts}
	require.Equal(t, "2026-06-01 08:30:00", knowledgeUpdatedAt(nil, []domain.Pattern{pattern}))
}
