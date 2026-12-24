package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSemanticConfigDefaultsAndBackwardCompatibility(t *testing.T) {
	seedDir := filepath.Join(t.TempDir(), ".skills-seed")
	require.NoError(t, os.MkdirAll(seedDir, 0o755))

	// 旧配置不含 semantic 段，应向后兼容并默认走 off + 本地校验器（agent_review=false）。
	legacyYAML := `profile:
  name: "legacy-project"
  mode: "project"
agent:
  engine: "claude"
`
	require.NoError(t, os.WriteFile(filepath.Join(seedDir, "config.yaml"), []byte(legacyYAML), 0o644))

	repo, err := NewRepository(seedDir, "en-US")
	require.NoError(t, err)
	require.Equal(t, SemanticModeOff, repo.GetSemanticConfig().EffectiveMode())
	require.False(t, repo.GetSemanticConfig().AgentReview)
	require.Equal(t, 1, repo.GetSemanticConfig().EffectiveMinExportedDelta())

	// 显式更新为 signature、开启 agent_review 并调整 min_exported_delta，应正确持久化并回读。
	cfg := repo.Get()
	cfg.Semantic.Mode = SemanticModeSignature
	cfg.Semantic.AgentReview = true
	cfg.Semantic.MinExportedDelta = 3
	require.NoError(t, repo.Update(cfg))

	reloaded, err := NewRepository(seedDir, "en-US")
	require.NoError(t, err)
	require.Equal(t, SemanticModeSignature, reloaded.GetSemanticConfig().EffectiveMode())
	require.True(t, reloaded.GetSemanticConfig().AgentReview)
	require.Equal(t, 3, reloaded.GetSemanticConfig().EffectiveMinExportedDelta())

	// 支持 full 与非法值归一化。
	require.Equal(t, SemanticModeOff, NormalizeSemanticMode(""))
	require.Equal(t, SemanticModeOff, NormalizeSemanticMode("off"))
	require.Equal(t, SemanticModeSignature, NormalizeSemanticMode("signature"))
	require.Equal(t, SemanticModeFull, NormalizeSemanticMode("full"))
	require.Equal(t, SemanticModeOff, NormalizeSemanticMode("unknown"))
	require.True(t, IsSupportedSemanticMode("off"))
	require.True(t, IsSupportedSemanticMode("signature"))
	require.True(t, IsSupportedSemanticMode("full"))
	require.False(t, IsSupportedSemanticMode("invalid"))
}
