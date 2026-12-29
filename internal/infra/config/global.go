package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"gopkg.in/yaml.v3"
)

const (
	// EnvSkillsSeedHome 允许通过环境变量覆盖全局配置目录（默认 ~/.skills-seed），便于隔离与单测。
	EnvSkillsSeedHome = "SKILLS_SEED_HOME"

	globalConfigFileName = "config.yaml"
	globalDirPerm        = 0o700
	globalFilePerm       = 0o600
)

// GlobalConfig 对应用户级 ~/.skills-seed/config.yaml，用于保存跨仓库复用的 LLM 凭据与默认配置。
type GlobalConfig struct {
	LLM GlobalLLMConfig `yaml:"llm"`
}

// GlobalLLMConfig 保存用户全局默认 LLM 厂商、端点、模型、并发上限、输出上限、推理强度及 API Key。
type GlobalLLMConfig struct {
	Provider        string `yaml:"provider,omitempty"`
	BaseURL         string `yaml:"base_url,omitempty"`
	Model           string `yaml:"model,omitempty"`
	APIKey          string `yaml:"api_key,omitempty"`
	Parallelism     int    `yaml:"parallelism,omitempty"`
	MaxTokens       int    `yaml:"max_tokens,omitempty"`
	ReasoningEffort string `yaml:"reasoning_effort,omitempty"`
}

// GlobalConfigDir 返回用户全局配置目录（优先 SKILLS_SEED_HOME，否则 ~/.skills-seed）。
func GlobalConfigDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv(EnvSkillsSeedHome)); override != "" {
		return filepath.Clean(override), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home directory: %w", err)
	}
	return filepath.Join(home, ".skills-seed"), nil
}

// GlobalConfigPath 返回用户全局配置文件路径。
func GlobalConfigPath() (string, error) {
	dir, err := GlobalConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, globalConfigFileName), nil
}

// LoadGlobalConfig 从默认路径加载用户全局配置；文件不存在时返回空配置且不报错。
func LoadGlobalConfig() (*GlobalConfig, error) {
	path, err := GlobalConfigPath()
	if err != nil {
		return nil, err
	}
	return LoadGlobalConfigFrom(path)
}

// LoadGlobalConfigFrom 从指定路径加载用户全局配置；文件不存在时返回空配置且不报错。
func LoadGlobalConfigFrom(path string) (*GlobalConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &GlobalConfig{}, nil
		}
		return nil, fmt.Errorf("read global config %s: %w", path, err)
	}
	var cfg GlobalConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse global config %s: %w", path, err)
	}
	cfg.LLM.Provider = NormalizeLLMProvider(cfg.LLM.Provider)
	cfg.LLM.BaseURL = strings.TrimSpace(cfg.LLM.BaseURL)
	cfg.LLM.Model = strings.TrimSpace(cfg.LLM.Model)
	cfg.LLM.APIKey = strings.TrimSpace(cfg.LLM.APIKey)
	cfg.LLM.ReasoningEffort = NormalizeLLMReasoningEffort(cfg.LLM.ReasoningEffort)
	if cfg.LLM.Parallelism < 0 {
		cfg.LLM.Parallelism = 0
	}
	if cfg.LLM.MaxTokens < 0 {
		cfg.LLM.MaxTokens = 0
	}
	return &cfg, nil
}

// SaveGlobalConfig 以 0600 权限原子写入用户全局配置。
func SaveGlobalConfig(cfg *GlobalConfig) error {
	path, err := GlobalConfigPath()
	if err != nil {
		return err
	}
	return SaveGlobalConfigTo(path, cfg)
}

// SaveGlobalConfigTo 将用户全局配置原子写入指定路径，目录权限 0700、文件权限 0600。
func SaveGlobalConfigTo(path string, cfg *GlobalConfig) error {
	if cfg == nil {
		cfg = &GlobalConfig{}
	}
	parallelism := cfg.LLM.Parallelism
	if parallelism < 0 {
		parallelism = 0
	}
	maxTokens := cfg.LLM.MaxTokens
	if maxTokens < 0 {
		maxTokens = 0
	}
	normalized := GlobalConfig{
		LLM: GlobalLLMConfig{
			Provider:        NormalizeLLMProvider(cfg.LLM.Provider),
			BaseURL:         strings.TrimSpace(cfg.LLM.BaseURL),
			Model:           strings.TrimSpace(cfg.LLM.Model),
			APIKey:          strings.TrimSpace(cfg.LLM.APIKey),
			Parallelism:     parallelism,
			MaxTokens:       maxTokens,
			ReasoningEffort: NormalizeLLMReasoningEffort(cfg.LLM.ReasoningEffort),
		},
	}
	if err := ValidateLLMProvider(normalized.LLM.Provider); err != nil {
		return err
	}
	if err := ValidateLLMReasoningEffort(normalized.LLM.ReasoningEffort); err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, globalDirPerm); err != nil {
		return fmt.Errorf("create global config directory %s: %w", dir, err)
	}
	_ = os.Chmod(dir, globalDirPerm)

	data, err := yaml.Marshal(&normalized)
	if err != nil {
		return fmt.Errorf("marshal global config: %w", err)
	}
	if err := fileio.WriteFileAtomic(path, data, globalFilePerm); err != nil {
		return fmt.Errorf("write global config %s: %w", path, err)
	}
	return nil
}

// ClearGlobalConfig 删除默认路径的全局凭据配置文件（不存在时静默成功）。
func ClearGlobalConfig() error {
	path, err := GlobalConfigPath()
	if err != nil {
		return err
	}
	return ClearGlobalConfigAt(path)
}

// ClearGlobalConfigAt 删除指定路径的全局配置文件（不存在时静默成功）。
func ClearGlobalConfigAt(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove global config %s: %w", path, err)
	}
	return nil
}

// MaskAPIKey 对 API Key 进行脱敏展示，避免在终端或日志中泄露明文密钥。
func MaskAPIKey(key string) string {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	n := len(runes)
	if n <= 8 {
		return "****"
	}
	prefix := 4
	if n >= 12 {
		prefix = 6
	}
	suffix := 4
	return string(runes[:prefix]) + "****" + string(runes[n-suffix:])
}
