package config

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/embedfs"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"gopkg.in/yaml.v3"
)

// Config 应用配置，映射 .skills-seed/config.yaml 的顶层结构。
type Config struct {
	Project   ProjectConfig   `yaml:"profile"`
	Workspace WorkspaceConfig `yaml:"workspace"`
	LLM       LLMConfig       `yaml:"llm"`
	CodeGraph CodeGraphConfig `yaml:"codegraph"`
	Semantic  SemanticConfig  `yaml:"semantic"`
	Learning  LearningConfig  `yaml:"learning"`
	Skills    SkillsConfig    `yaml:"skills"`
	Logging   LoggingConfig   `yaml:"logging"`
	Exclude   ExcludeConfig   `yaml:"exclude"` // 全局排除配置
}

// SemanticMode 控制学习与同步阶段的语义分析策略。
type SemanticMode string

const (
	// SemanticModeOff 仅执行本地静态索引、文件指纹与确定性生成，不调用外部 Agent。
	SemanticModeOff SemanticMode = "off"
	// SemanticModeSignature 仅在导出符号签名或结构发生变更时触发语义分析（默认）。
	SemanticModeSignature SemanticMode = "signature"
	// SemanticModeFull 对全部变更候选触发语义分析。
	SemanticModeFull SemanticMode = "full"
)

// NormalizeSemanticMode 将配置或 CLI 中的 semantic.mode 归一化为受支持取值。
// 默认值为 off（零 Agent 极速同步），通过配置或 --semantic 显式启用 signature / full。
func NormalizeSemanticMode(mode string) SemanticMode {
	switch SemanticMode(strings.ToLower(strings.TrimSpace(mode))) {
	case SemanticModeSignature:
		return SemanticModeSignature
	case SemanticModeFull:
		return SemanticModeFull
	default:
		return SemanticModeOff
	}
}

// IsSupportedSemanticMode 判断 semantic.mode 取值是否合法（空值允许并回退默认值）。
func IsSupportedSemanticMode(mode string) bool {
	switch SemanticMode(strings.ToLower(strings.TrimSpace(mode))) {
	case "", SemanticModeOff, SemanticModeSignature, SemanticModeFull:
		return true
	default:
		return false
	}
}

// SemanticConfig 控制语义增量门控与本地筛选阈值。
type SemanticConfig struct {
	Mode             SemanticMode `yaml:"mode"`               // off / signature / full，默认 off
	MinExportedDelta int          `yaml:"min_exported_delta"` // 本地筛选触发阈值，默认 1

	defaultsApplied bool `yaml:"-"`
}

func defaultSemanticConfig() SemanticConfig {
	return SemanticConfig{
		Mode:             SemanticModeOff,
		MinExportedDelta: 1,
		defaultsApplied:  true,
	}
}

// EffectiveMode 返回归一化后的语义模式。
func (c SemanticConfig) EffectiveMode() SemanticMode {
	return NormalizeSemanticMode(string(c.Mode))
}

// EffectiveMinExportedDelta 返回有效的导出符号变更阈值。
func (c SemanticConfig) EffectiveMinExportedDelta() int {
	if c.MinExportedDelta <= 0 {
		return 1
	}
	return c.MinExportedDelta
}

// UnmarshalYAML 在应用默认值的同时保留显式设置的布尔值。
func (c *SemanticConfig) UnmarshalYAML(value *yaml.Node) error {
	type rawSemanticConfig SemanticConfig
	defaults := rawSemanticConfig(defaultSemanticConfig())
	if err := value.Decode(&defaults); err != nil {
		return err
	}
	*c = SemanticConfig(defaults)
	c.defaultsApplied = true
	return nil
}

// CodeGraphConfig 控制本地结构索引使用的 SDK 来源。
type CodeGraphConfig struct {
	Runtime string `yaml:"runtime"` // auto 优先外置后回退内置；external 和 embedded 只使用指定来源
}

// EffectiveRuntime 为旧配置提供默认选择。
func (c CodeGraphConfig) EffectiveRuntime() string {
	switch c.Runtime {
	case "external", "embedded":
		return c.Runtime
	default:
		return "auto"
	}
}

// ProjectConfig 保存当前项目或工作区根的身份信息。
type ProjectConfig struct {
	Name          string `yaml:"name"`           // 项目或工作区名称
	Mode          string `yaml:"mode"`           // 初始化模式：project 或 workspace
	Language      string `yaml:"language"`       // 主语言，用于提示词上下文
	InitializedAt string `yaml:"initialized_at"` // 改用字符串存储，更易读
	GitRemote     string `yaml:"git_remote"`     // Git 远程地址
	RootPath      string `yaml:"root_path"`      // 项目或工作区根目录绝对路径
	Locale        string `yaml:"locale"`         // 语言设置：zh-CN, en-US
}

// WorkspaceConfig 保存工作区模式下的子项目列表、并发度及可选手工声明的跨项目边界。
type WorkspaceConfig struct {
	Parallelism       int                          `yaml:"parallelism,omitempty"`         // 工作区并发调度/扫描的子项目数（与 llm.parallelism 解耦），0 表示默认值 4
	ExposeChildSkills bool                         `yaml:"expose_child_skills,omitempty"` // 是否在工作区根技能目录（skills.dir 及 skills.links）为子项目 Skill 维护受管相对软链，默认 false（根 SKILL.md 已内联子项目路由表，零软链且默认兼容 Windows/Git）
	Projects          []WorkspaceProjectConfig     `yaml:"projects"`
	Shared            []domain.WorkspacePath       `yaml:"shared,omitempty"`
	Contracts         []domain.WorkspacePath       `yaml:"contracts,omitempty"`
	Infra             []domain.WorkspacePath       `yaml:"infra,omitempty"`
	Dependencies      []domain.WorkspaceDependency `yaml:"dependencies,omitempty"`
}

// WorkspaceProjectConfig 描述一个工作区子项目的路径、类型和语言。
type WorkspaceProjectConfig struct {
	ID       string `yaml:"id"`       // 子项目唯一标识
	Path     string `yaml:"path"`     // 相对工作区根目录的路径
	Type     string `yaml:"type"`     // 子项目类型，如 frontend、backend、library
	Language string `yaml:"language"` // 子项目主语言
}

// ExcludeConfig 控制学习、预览和结构化分析共享的全局排除边界。
type ExcludeConfig struct {
	GitIgnore bool     `yaml:"gitignore"` // 是否叠加 Git ignore 规则过滤文件
	Paths     []string `yaml:"paths"`     // 需要排除的相对路径或 glob

	defaultsApplied bool `yaml:"-"`
}

func defaultExcludeConfig() ExcludeConfig {
	return ExcludeConfig{
		GitIgnore:       true,
		Paths:           DefaultExcludePatterns(),
		defaultsApplied: true,
	}
}

// UnmarshalYAML 在应用默认值的同时保留显式设置的 false 值。
func (c *ExcludeConfig) UnmarshalYAML(value *yaml.Node) error {
	type rawExcludeConfig ExcludeConfig
	defaults := rawExcludeConfig(defaultExcludeConfig())
	if err := value.Decode(&defaults); err != nil {
		return err
	}
	*c = ExcludeConfig(defaults)
	c.defaultsApplied = true
	return nil
}

// RetryConfig 可重试错误（429/529 等）的重试配置
type RetryConfig struct {
	MaxRetries      int `yaml:"max_retries"`      // 最大重试次数，0 表示不重试
	InitialInterval int `yaml:"initial_interval"` // 首次重试等待秒数
	MaxInterval     int `yaml:"max_interval"`     // 最大等待秒数（指数退避上限）
}

// DefaultRetryConfig 返回默认重试配置（至少 5 次退避重试以抵御高并发 429/529 限流）
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxRetries:      5,
		InitialInterval: 2,
		MaxInterval:     40,
	}
}

// EffectiveMaxRetries 返回有效最大重试次数
func (r RetryConfig) EffectiveMaxRetries() int {
	if r.MaxRetries <= 0 {
		return DefaultRetryConfig().MaxRetries
	}
	return r.MaxRetries
}

// EffectiveInitialInterval 返回有效首次重试等待时间
func (r RetryConfig) EffectiveInitialInterval() time.Duration {
	if r.InitialInterval <= 0 {
		return time.Duration(DefaultRetryConfig().InitialInterval) * time.Second
	}
	return time.Duration(r.InitialInterval) * time.Second
}

// EffectiveMaxInterval 返回有效最大等待时间
func (r RetryConfig) EffectiveMaxInterval() time.Duration {
	if r.MaxInterval <= 0 {
		return time.Duration(DefaultRetryConfig().MaxInterval) * time.Second
	}
	return time.Duration(r.MaxInterval) * time.Second
}

// WaitDuration 计算第 attempt 次（0-based）重试的等待时间，指数退避。
// 防止负值配置或大 attempt 导致位移/乘法溢出为负数而退化为零延迟重试。
func (r RetryConfig) WaitDuration(attempt int) time.Duration {
	initial := r.EffectiveInitialInterval()
	maximum := r.EffectiveMaxInterval()
	if initial <= 0 {
		initial = time.Duration(DefaultRetryConfig().InitialInterval) * time.Second
	}
	if maximum <= 0 {
		maximum = time.Duration(DefaultRetryConfig().MaxInterval) * time.Second
	}
	if maximum < initial {
		maximum = initial
	}
	if attempt <= 0 {
		return initial
	}
	wait := initial
	for i := 0; i < attempt; i++ {
		if wait >= maximum || wait > maximum/2 {
			return maximum
		}
		wait *= 2
	}
	if wait > maximum {
		return maximum
	}
	return wait
}

// LearningConfig 控制 learn current 的默认学习范围。
type LearningConfig struct {
	Current CurrentLearningConfig `yaml:"current"` // learn current 的文件范围和结构化上下文配置

	defaultsApplied bool `yaml:"-"`
}

func defaultLearningConfig() LearningConfig {
	return LearningConfig{
		Current:         defaultCurrentLearningConfig(),
		defaultsApplied: true,
	}
}

// UnmarshalYAML 在应用默认值的同时保留显式设置的 false 值。
func (c *LearningConfig) UnmarshalYAML(value *yaml.Node) error {
	type rawLearningConfig LearningConfig
	defaults := rawLearningConfig(defaultLearningConfig())
	if err := value.Decode(&defaults); err != nil {
		return err
	}
	*c = LearningConfig(defaults)
	c.defaultsApplied = true
	return nil
}

// LearningMode 控制 learn current 在速度和学习深度之间的取舍。
type LearningMode string

const (
	LearningModeFast   LearningMode = "fast"   // 缩小证据探索范围，只保留最清晰的高价值模式
	LearningModeNormal LearningMode = "normal" // 默认，以高精准率准入模式库
	LearningModeDeep   LearningMode = "deep"   // 扩大证据探索范围，不降低模式准入标准
)

// NormalizeLearningMode 把配置中的学习模式归一化为受支持的取值。
func NormalizeLearningMode(mode string) LearningMode {
	switch LearningMode(strings.ToLower(strings.TrimSpace(mode))) {
	case LearningModeFast:
		return LearningModeFast
	case LearningModeDeep:
		return LearningModeDeep
	default:
		return LearningModeNormal
	}
}

// CurrentLearningConfig 控制语义学习策略；对旧版遗留 YAML 字段保持宽容反序列化兼容。
type CurrentLearningConfig struct {
	Mode LearningMode `yaml:"mode"` // 学习模式：fast、normal、deep

	defaultsApplied bool `yaml:"-"`
}

func defaultCurrentLearningConfig() CurrentLearningConfig {
	return CurrentLearningConfig{
		Mode:            LearningModeNormal,
		defaultsApplied: true,
	}
}

// UnmarshalYAML 在应用默认值的同时保留显式设置的 false 值。
func (c *CurrentLearningConfig) UnmarshalYAML(value *yaml.Node) error {
	type rawCurrentLearningConfig CurrentLearningConfig
	defaults := rawCurrentLearningConfig(defaultCurrentLearningConfig())
	if err := value.Decode(&defaults); err != nil {
		return err
	}
	*c = CurrentLearningConfig(defaults)
	c.defaultsApplied = true
	return nil
}

// LoggingConfig 控制命令运行文件日志的开关、级别、目录和保留数量。
type LoggingConfig struct {
	Enabled     bool   `yaml:"enabled"`       // 是否写入 runtime 文件日志；默认关闭
	Level       string `yaml:"level"`         // 日志级别：DEBUG, INFO, WARN, ERROR
	LogsPath    string `yaml:"logs_path"`     // 日志路径（相对于 .skills-seed 目录）
	MaxLogFiles int    `yaml:"max_log_files"` // 最大日志文件数量
}

// SkillsConfig 控制生成的 Skills 主输出基目录、可选软链镜像基目录、显式名称和 AI/Skills 内容语言。
type SkillsConfig struct {
	Name   string   `yaml:"name"`   // 显式 Skill 名称；留空时按项目或工作区名称生成
	Dir    string   `yaml:"dir"`    // 主输出基目录，默认 ".agents/skills"；完整落盘路径为 <dir>/<skillName>
	Links  []string `yaml:"links"`  // 可选相对软链镜像基目录列表，默认空 []
	Locale string   `yaml:"locale"` // AI 输出、沉淀内容和生成 Skills 的语言：zh-CN, en-US
}

// EffectiveSkillsTarget 返回生成 Skills 使用的内部目标键（统一返回 "default"）。
func EffectiveSkillsTarget(_ SkillsConfig) string {
	return DefaultSkillsTarget
}

// EffectiveSkillsDir 返回主输出基目录（默认 ".agents/skills"，与 LLM 引擎彻底解耦）。
func EffectiveSkillsDir(skills SkillsConfig) string {
	if dir := CleanSkillsRelativePath(skills.Dir); dir != "" {
		return dir
	}
	return DefaultSkillsDir
}

// EffectiveSkillsLinks 返回去重、清洗且排除自身主目录的相对软链镜像基目录列表（默认空切片）。
func EffectiveSkillsLinks(skills SkillsConfig) []string {
	primaryDir := EffectiveSkillsDir(skills)
	out := make([]string, 0, len(skills.Links))
	seen := make(map[string]struct{}, len(skills.Links))
	for _, raw := range skills.Links {
		cleaned := CleanSkillsRelativePath(raw)
		if cleaned == "" {
			continue
		}
		if cleaned == primaryDir {
			continue
		}
		if _, exists := seen[cleaned]; exists {
			continue
		}
		seen[cleaned] = struct{}{}
		out = append(out, cleaned)
	}
	return out
}

// EffectiveSkillsOutputPath 根据项目元信息与 SkillsConfig 解析主输出完整相对路径（<skills.dir>/<skillName>）。
func EffectiveSkillsOutputPath(project ProjectConfig, skills SkillsConfig) string {
	dir := EffectiveSkillsDir(skills)
	name := strings.TrimSpace(skills.Name)
	if name == "" {
		if strings.TrimSpace(project.Name) != "" {
			name = ConfiguredSkillName(project, skills)
		} else {
			name = DefaultSkillsFallbackName
		}
	}
	return joinSkillsOutputPath(dir, name)
}

func joinSkillsOutputPath(dir, name string) string {
	dir = strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(dir), `\`, "/"), "/")
	name = strings.Trim(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"), "/")
	if dir == "" {
		return name
	}
	if name == "" {
		return dir
	}
	return dir + "/" + name
}

// Repository 配置仓储
type Repository struct {
	configPath   string
	config       *Config
	existsOnDisk bool // 标记 config.yaml 是否真实落盘存在（只读模式加载空 .skills-seed 目录时为 false）
}

var errConfigFileNotExist = errors.New("config file does not exist")

// NewRepository 创建配置仓储（缺失 config.yaml 时自动生成并落盘默认配置）。
func NewRepository(seedPath string, locale string) (*Repository, error) {
	return newRepository(seedPath, locale, false)
}

// OpenReadOnlyRepository 以只读模式打开配置仓储：绝不自动创建或改写 config.yaml。
// 若 config.yaml 不存在，则在内存中构造默认配置并将 HasConfigFile 标记为 false。
func OpenReadOnlyRepository(seedPath string, locale string) (*Repository, error) {
	return newRepository(seedPath, locale, true)
}

func newRepository(seedPath string, locale string, readOnly bool) (*Repository, error) {
	configPath := filepath.Join(seedPath, "config.yaml")

	repo := &Repository{
		configPath: configPath,
	}

	// 加载配置
	cfg, err := repo.load()
	if err != nil {
		// 仅在 config.yaml 文件自身确实不存在（非悬空软链、非 logs_path ENOENT、非权限/IO 错误）时回退默认配置。
		if errors.Is(err, errConfigFileNotExist) {
			cfg = repo.defaultConfig(locale)
			if !readOnly {
				if err := repo.save(cfg); err != nil {
					return nil, err
				}
				repo.existsOnDisk = true
			}
		} else {
			return nil, err
		}
	} else {
		repo.existsOnDisk = true
	}

	repo.config = cfg
	return repo, nil
}

// HasConfigFile 返回当前配置仓储对应的 config.yaml 是否真实存在于磁盘。
func (r *Repository) HasConfigFile() bool {
	return r != nil && r.existsOnDisk
}

// Get 获取配置
func (r *Repository) Get() *Config {
	return r.config
}

// Update 更新配置
func (r *Repository) Update(cfg *Config) error {
	if cfg != nil {
		r.normalizeConfig(cfg)
	}
	if err := r.save(cfg); err != nil {
		return err
	}
	r.existsOnDisk = true
	r.config = cfg
	return nil
}

// load 加载配置
func (r *Repository) load() (*Config, error) {
	data, err := os.ReadFile(r.configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// 先用 Lstat 排除悬空 config.yaml 符号链接，仅当文件自身不存在时标记 errConfigFileNotExist。
			if _, lstatErr := os.Lstat(r.configPath); os.IsNotExist(lstatErr) {
				return nil, fmt.Errorf("%s: %w (%w)", i18n.Get("ConfigReadFailed"), errConfigFileNotExist, err)
			}
		}
		return nil, fmt.Errorf("%s: %w", i18n.Get("ConfigReadFailed"), err)
	}
	if err := rejectDeprecatedConfigKeys(data); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("ConfigParseFailed"), err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("ConfigParseFailed"), err)
	}

	r.normalizeConfig(&cfg)
	seedDir := filepath.Dir(r.configPath)
	if err := validateLogsPathWithinSeed(seedDir, cfg.Logging.LogsPath); err != nil {
		return nil, err
	}
	if err := validateSkillsConfig(cfg.Skills); err != nil {
		return nil, err
	}
	// 运行时权威 projectRoot 一律从 filepath.Dir(seedPath) 规范推导，不再信任配置内 profile.root_path。
	if absSeed, err := filepath.Abs(seedDir); err == nil {
		cleanedSeed := filepath.Clean(absSeed)
		if filepath.Base(cleanedSeed) == ".skills-seed" {
			cfg.Project.RootPath = filepath.Clean(filepath.Dir(cleanedSeed))
		}
	}
	return &cfg, nil
}

func validateLogsPathWithinSeed(seedPath, logsPath string) error {
	trimmed := strings.TrimSpace(logsPath)
	if trimmed == "" {
		return nil
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "~") {
		return fmt.Errorf("logging.logs_path %q must be a relative path inside %q", logsPath, seedPath)
	}
	cleaned := filepath.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return fmt.Errorf("logging.logs_path %q must be a subdirectory inside seed directory %q", logsPath, seedPath)
	}
	absSeed, err := filepath.Abs(seedPath)
	if err != nil {
		return err
	}
	absSeed = filepath.Clean(absSeed)
	if info, lerr := os.Lstat(absSeed); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("seed directory %q must not be a symlink", seedPath)
	} else if lerr != nil && !os.IsNotExist(lerr) {
		return lerr
	}
	parentPath, err := resolveConfigPathFromAncestor(filepath.Dir(absSeed))
	if err != nil {
		return err
	}
	rootPath, err := resolveConfigPathFromAncestor(absSeed)
	if err != nil {
		return err
	}
	seedRel, err := filepath.Rel(parentPath, rootPath)
	if err != nil {
		return err
	}
	if seedRel == ".." || strings.HasPrefix(seedRel, ".."+string(filepath.Separator)) || filepath.IsAbs(seedRel) {
		return fmt.Errorf("seed directory %q resolves outside its parent directory", seedPath)
	}
	targetPath, err := resolveConfigPathFromAncestor(filepath.Join(absSeed, cleaned))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootPath, targetPath)
	if err != nil {
		return err
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("logging.logs_path %q resolves outside seed directory %q", logsPath, seedPath)
	}
	return nil
}

func resolveConfigPathFromAncestor(path string) (string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	absPath = filepath.Clean(absPath)
	current := absPath
	missingParts := make([]string, 0)
	for {
		if _, err := os.Lstat(current); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("no existing ancestor for path %q", path)
		}
		missingParts = append(missingParts, filepath.Base(current))
		current = parent
	}
	resolved, err := filepath.EvalSymlinks(current)
	if err != nil {
		return "", err
	}
	for i := len(missingParts) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, missingParts[i])
	}
	return filepath.Clean(resolved), nil
}

func validateSkillsConfig(skills SkillsConfig) error {
	if err := ValidateSkillsName(skills.Name); err != nil {
		return err
	}
	if err := ValidateSkillsDir(skills.Dir); err != nil {
		return err
	}
	return ValidateSkillsLinks(skills.Links)
}

func rejectDeprecatedConfigKeys(data []byte) error {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return err
	}
	doc := configDocument(&root)
	if doc == nil || doc.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(doc.Content); i += 2 {
		key := doc.Content[i].Value
		val := doc.Content[i+1]
		if key == "file_filter" {
			return fmt.Errorf("deprecated config key file_filter; use exclude.gitignore")
		}
		if key == "llm" && val != nil && val.Kind == yaml.MappingNode {
			for j := 0; j+1 < len(val.Content); j += 2 {
				if val.Content[j].Value == "api_key" && strings.TrimSpace(val.Content[j+1].Value) != "" {
					return fmt.Errorf("plaintext llm.api_key is not allowed in project .skills-seed/config.yaml; use 'skills-seed auth', environment variables, or llm.api_key_env")
				}
			}
		}
	}
	return nil
}

// save 保存配置（保留注释）
func (r *Repository) save(cfg *Config) error {
	if err := validateLogsPathWithinSeed(filepath.Dir(r.configPath), cfg.Logging.LogsPath); err != nil {
		return err
	}
	if err := validateSkillsConfig(cfg.Skills); err != nil {
		return err
	}
	// 确保目录存在
	if err := os.MkdirAll(filepath.Dir(r.configPath), 0755); err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("ConfigCreateDirFailed"), err)
	}

	root, err := r.loadConfigYAMLNode(cfg)
	if err != nil {
		return r.saveWithMarshal(cfg)
	}

	applyConfigNodeValues(root, cfg)

	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(root); err != nil {
		_ = encoder.Close()
		return r.saveWithMarshal(cfg)
	}
	if err := encoder.Close(); err != nil {
		return r.saveWithMarshal(cfg)
	}

	content := formatTopLevelModuleSpacing(buf.String())
	var parsed Config
	if err := yaml.Unmarshal([]byte(content), &parsed); err != nil {
		return r.saveWithMarshal(cfg)
	}

	// 原子写入文件，避免进程异常中断导致 config.yaml 被截断为空文件
	if err := fileio.WriteFileAtomic(r.configPath, []byte(content), 0644); err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("ConfigWriteFailed"), err)
	}

	return nil
}

func (r *Repository) loadConfigYAMLNode(cfg *Config) (*yaml.Node, error) {
	data, err := os.ReadFile(r.configPath)
	if err != nil {
		data, err = r.defaultConfigTemplate(cfg)
		if err != nil {
			return nil, err
		}
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	if len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New(i18n.Get("ConfigYAMLRootNotMapping"))
	}
	return &root, nil
}

func (r *Repository) defaultConfigTemplate(cfg *Config) ([]byte, error) {
	locale := DefaultToolLocale
	if cfg != nil && cfg.Project.Locale != "" {
		locale = cfg.Project.Locale
	} else if r.config != nil && r.config.Project.Locale != "" {
		locale = r.config.Project.Locale
	}
	templateName := fmt.Sprintf("templates/config/config.yaml.%s.tmpl", locale)
	templateData, err := embedfs.FS.ReadFile(templateName)
	if err == nil {
		return templateData, nil
	}
	if locale != DefaultToolLocale {
		return embedfs.FS.ReadFile("templates/config/config.yaml." + DefaultToolLocale + ".tmpl")
	}
	return nil, err
}

// saveWithMarshal 使用 yaml.Marshal 保存（后备方案，会丢失注释）
func (r *Repository) saveWithMarshal(cfg *Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("ConfigMarshalFailed"), err)
	}

	if err := fileio.WriteFileAtomic(r.configPath, data, 0644); err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("ConfigWriteFailed"), err)
	}

	return nil
}

// defaultConfig 默认配置
func (r *Repository) defaultConfig(locale string) *Config {
	locale = normalizeLocale(locale)

	// 根据语言选择对应的模板文件
	templateName := fmt.Sprintf("templates/config/config.yaml.%s.tmpl", locale)
	templateData, err := embedfs.FS.ReadFile(templateName)
	if err != nil {
		// 如果指定语言的模板不存在，使用中文模板
		if locale != DefaultToolLocale {
			templateData, err = embedfs.FS.ReadFile("templates/config/config.yaml." + DefaultToolLocale + ".tmpl")
			if err != nil {
				// 如果中文模板也失败，使用最小后备配置
				return r.fallbackDefaultConfig(locale)
			}
		} else {
			// 如果读取模板失败，使用最小后备配置
			return r.fallbackDefaultConfig(locale)
		}
	}

	var cfg Config
	if err := yaml.Unmarshal(templateData, &cfg); err != nil {
		// 如果解析失败，使用最小后备配置
		return r.fallbackDefaultConfig(locale)
	}

	// 以代码侧收紧后的默认排除规则为准，避免内嵌模板中的宽泛 ".*" 误伤嵌套源码模板目录。
	cfg.Exclude.Paths = DefaultExcludePatterns()

	// 确保语言设置正确
	if cfg.Project.Locale == "" {
		cfg.Project.Locale = locale
	}

	// 设置初始化时间
	cfg.Project.InitializedAt = time.Now().Format("2006-01-02 15:04:05")
	r.normalizeConfig(&cfg)

	return &cfg
}

// NormalizeLoadedConfig 归一化已反序列化的配置（包含旧仓库 agent: 字段向 llm: 的静默兼容接管）。
func NormalizeLoadedConfig(cfg *Config) {
	if cfg == nil {
		return
	}
	normalizeExcludeConfig(cfg)
	normalizeSemanticConfig(cfg)
	normalizeLearningConfig(cfg)
	normalizeLLMConfig(cfg)
	normalizeSkillsConfig(cfg)
	normalizeProjectConfig(cfg)
}

func (r *Repository) normalizeConfig(cfg *Config) {
	NormalizeLoadedConfig(cfg)
}

func normalizeSemanticConfig(cfg *Config) {
	if !cfg.Semantic.defaultsApplied {
		cfg.Semantic = defaultSemanticConfig()
	}
	cfg.Semantic.Mode = NormalizeSemanticMode(string(cfg.Semantic.Mode))
	if cfg.Semantic.MinExportedDelta <= 0 {
		cfg.Semantic.MinExportedDelta = 1
	}
	cfg.Semantic.defaultsApplied = true
}

func normalizeExcludeConfig(cfg *Config) {
	if !cfg.Exclude.defaultsApplied {
		cfg.Exclude = defaultExcludeConfig()
	}
	cfg.Exclude.Paths = normalizeLegacyExcludePatterns(cfg.Exclude.Paths)
}

// normalizeLegacyExcludePatterns 在加载存量配置时，将历史遗留的裸条目 ".*"
// 原地展开替换为新版安全隐藏元目录排除集并去重，完整保留用户自定义排除项。
func normalizeLegacyExcludePatterns(paths []string) []string {
	hasLegacyDotWildcard := false
	for _, p := range paths {
		if strings.TrimSpace(p) == ".*" {
			hasLegacyDotWildcard = true
			break
		}
	}
	if !hasLegacyDotWildcard {
		return paths
	}

	hiddenDefaults := DefaultHiddenExcludePatterns()
	out := make([]string, 0, len(paths)+len(hiddenDefaults))
	seen := make(map[string]struct{}, len(paths)+len(hiddenDefaults))
	appendUnique := func(pattern string) {
		trimmed := strings.TrimSpace(pattern)
		if trimmed == "" {
			return
		}
		if _, exists := seen[trimmed]; exists {
			return
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}

	for _, p := range paths {
		trimmed := strings.TrimSpace(p)
		if trimmed == ".*" {
			for _, replacement := range hiddenDefaults {
				appendUnique(replacement)
			}
			continue
		}
		appendUnique(trimmed)
	}
	return out
}

func normalizeLearningConfig(cfg *Config) {
	if !cfg.Learning.defaultsApplied {
		cfg.Learning = defaultLearningConfig()
	}
	if !cfg.Learning.Current.defaultsApplied {
		cfg.Learning.Current = defaultCurrentLearningConfig()
	}
	cfg.Learning.Current.Mode = NormalizeLearningMode(string(cfg.Learning.Current.Mode))
	cfg.Learning.Current.defaultsApplied = true
}

func normalizeLLMConfig(cfg *Config) {
	cfg.LLM.Provider = NormalizeLLMProvider(cfg.LLM.Provider)
	cfg.LLM.BaseURL = strings.TrimSpace(cfg.LLM.BaseURL)
	cfg.LLM.Model = strings.TrimSpace(cfg.LLM.Model)
	cfg.LLM.APIKeyEnv = strings.TrimSpace(cfg.LLM.APIKeyEnv)
	cfg.LLM.ReasoningEffort = NormalizeLLMReasoningEffort(cfg.LLM.ReasoningEffort)
	if cfg.LLM.Timeout <= 0 {
		cfg.LLM.Timeout = DefaultLLMTimeout
	}
	if cfg.LLM.Parallelism < 0 {
		cfg.LLM.Parallelism = 0
	}
	if cfg.LLM.MaxTokens < 0 {
		cfg.LLM.MaxTokens = 0
	}
	if cfg.Workspace.Parallelism < 0 {
		cfg.Workspace.Parallelism = 0
	}
}

func normalizeSkillsConfig(cfg *Config) {
	cfg.Skills.Locale = normalizeSkillsLocale(cfg.Skills.Locale)
	cfg.Skills.Name = strings.TrimSpace(cfg.Skills.Name)
	cfg.Skills.Dir = CleanSkillsRelativePath(cfg.Skills.Dir)
	if cfg.Skills.Dir == "" {
		cfg.Skills.Dir = DefaultSkillsDir
	}

	cleanedLinks := make([]string, 0, len(cfg.Skills.Links))
	seenLinks := make(map[string]struct{}, len(cfg.Skills.Links))
	for _, raw := range cfg.Skills.Links {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			// 保留空项以便校验逻辑能明确报错，而不是静默吞掉非法配置。
			cleanedLinks = append(cleanedLinks, "")
			continue
		}
		cleaned := CleanSkillsRelativePath(trimmed)
		if cleaned == cfg.Skills.Dir {
			continue
		}
		if _, exists := seenLinks[cleaned]; exists {
			continue
		}
		seenLinks[cleaned] = struct{}{}
		cleanedLinks = append(cleanedLinks, cleaned)
	}
	cfg.Skills.Links = cleanedLinks
}

func normalizeProjectConfig(cfg *Config) {
	if cfg.Project.Mode == "" {
		cfg.Project.Mode = domain.ModeProject
	}
	if cfg.Project.Mode != domain.ModeProject && cfg.Project.Mode != domain.ModeWorkspace {
		cfg.Project.Mode = domain.ModeProject
	}
	cfg.Project.GitRemote = SanitizeGitRemote(cfg.Project.GitRemote)
}

func normalizeLocale(locale string) string {
	return NormalizeToolLocale(locale)
}

func normalizeSkillsLocale(locale string) string {
	return NormalizeSkillsLocale(locale)
}

// fallbackDefaultConfig 是模板不可用时的最小后备配置
func (r *Repository) fallbackDefaultConfig(locale string) *Config {
	if locale == "" {
		locale = DefaultToolLocale
	}

	return &Config{
		Project: ProjectConfig{
			Name:          "project",
			Mode:          domain.ModeProject,
			Language:      "",
			InitializedAt: time.Now().Format("2006-01-02 15:04:05"),
			Locale:        locale,
		},
		LLM: LLMConfig{
			Timeout:     DefaultLLMTimeout,
			Parallelism: 0,
			Retry:       DefaultRetryConfig(),
		},
		CodeGraph: CodeGraphConfig{Runtime: "auto"},
		Semantic:  defaultSemanticConfig(),
		Learning:  defaultLearningConfig(),
		Skills: SkillsConfig{
			Dir:    DefaultSkillsDir,
			Links:  []string{},
			Locale: DefaultSkillsLocale,
		},
		Workspace: WorkspaceConfig{},
		Logging: LoggingConfig{
			Level:       "DEBUG",
			LogsPath:    "runtime/logs",
			MaxLogFiles: 30,
		},
		Exclude: defaultExcludeConfig(),
	}
}

// Reader 配置读取接口（供 service 层依赖）
type Reader interface {
	GetProjectConfig() ProjectConfig
	GetWorkspaceConfig() WorkspaceConfig
	GetLLMConfig() LLMConfig
	GetCodeGraphConfig() CodeGraphConfig
	GetSemanticConfig() SemanticConfig
	GetLearningConfig() LearningConfig
	GetCurrentLearningConfig() CurrentLearningConfig
	GetSkillsConfig() SkillsConfig
	GetLoggingConfig() LoggingConfig
	GetExcludeConfig() ExcludeConfig
	GetExclude() []string
	GetToolLocale() string
	GetSkillsLocale() string
	GetEffectiveLLMProvider() string
	GetEffectiveSkillsTarget() string
	GetEffectiveSkillsDir() string
	GetEffectiveSkillsLinks() []string
	GetEffectiveSkillsPath() string
	GetWorkspaceProjects() []WorkspaceProjectConfig
}

// GetProjectConfig 获取项目配置
func (r *Repository) GetProjectConfig() ProjectConfig {
	return r.config.Project
}

// GetWorkspaceConfig 获取工作区配置
func (r *Repository) GetWorkspaceConfig() WorkspaceConfig {
	return r.config.Workspace
}

// GetLLMConfig 获取项目级 LLM 配置
func (r *Repository) GetLLMConfig() LLMConfig {
	return r.config.LLM
}

// GetCodeGraphConfig 获取 CodeGraph 运行时选择。
func (r *Repository) GetCodeGraphConfig() CodeGraphConfig {
	return r.config.CodeGraph
}

// GetSemanticConfig 获取语义分析模式与复审配置。
func (r *Repository) GetSemanticConfig() SemanticConfig {
	return r.config.Semantic
}

// GetLearningConfig 获取学习配置
func (r *Repository) GetLearningConfig() LearningConfig {
	return r.config.Learning
}

// GetCurrentLearningConfig 获取 learn current 配置。
func (r *Repository) GetCurrentLearningConfig() CurrentLearningConfig {
	return r.config.Learning.Current
}

// GetSkillsConfig 获取 Skills 配置
func (r *Repository) GetSkillsConfig() SkillsConfig {
	return r.config.Skills
}

// GetLoggingConfig 获取日志配置
func (r *Repository) GetLoggingConfig() LoggingConfig {
	return r.config.Logging
}

// GetExcludeConfig 获取全局排除配置。
func (r *Repository) GetExcludeConfig() ExcludeConfig {
	return r.config.Exclude
}

// GetExclude 获取排除配置
func (r *Repository) GetExclude() []string {
	return r.config.Exclude.Paths
}

// GetToolLocale 返回 CLI 输出和运行界面使用的语言。
func (r *Repository) GetToolLocale() string {
	return normalizeLocale(r.config.Project.Locale)
}

// GetSkillsLocale 返回 AI 输出、沉淀内容和生成 Skills 使用的语言。
func (r *Repository) GetSkillsLocale() string {
	return normalizeSkillsLocale(r.config.Skills.Locale)
}

// GetEffectiveLLMProvider 返回项目级配置的 LLM 厂商（空值表示继承环境变量或全局配置）。
func (r *Repository) GetEffectiveLLMProvider() string {
	return NormalizeLLMProvider(r.config.LLM.Provider)
}

// GetEffectiveSkillsTarget 返回生成 Skills 使用的内部目标键。
func (r *Repository) GetEffectiveSkillsTarget() string {
	return EffectiveSkillsTarget(r.config.Skills)
}

// GetEffectiveSkillsDir 返回 Skills 主输出基目录（默认 ".agents/skills"）。
func (r *Repository) GetEffectiveSkillsDir() string {
	return EffectiveSkillsDir(r.config.Skills)
}

// GetEffectiveSkillsLinks 返回 Skills 相对软链镜像基目录列表（默认空切片）。
func (r *Repository) GetEffectiveSkillsLinks() []string {
	return EffectiveSkillsLinks(r.config.Skills)
}

// GetEffectiveSkillsPath 返回当前有效 Skills 主输出完整相对路径。
func (r *Repository) GetEffectiveSkillsPath() string {
	return EffectiveSkillsOutputPath(r.config.Project, r.config.Skills)
}

// GetWorkspaceProjects 返回配置中的工作区子项目列表副本。
func (r *Repository) GetWorkspaceProjects() []WorkspaceProjectConfig {
	projects := make([]WorkspaceProjectConfig, len(r.config.Workspace.Projects))
	copy(projects, r.config.Workspace.Projects)
	return projects
}

// SetProjectName 设置项目名称
func (r *Repository) SetProjectName(name string) error {
	r.config.Project.Name = name
	return r.Update(r.config)
}

// SetProjectMode 设置初始化模式
func (r *Repository) SetProjectMode(mode string) error {
	r.config.Project.Mode = mode
	return r.Update(r.config)
}

// SetProjectLanguage 设置项目语言
func (r *Repository) SetProjectLanguage(language string) error {
	r.config.Project.Language = language
	return r.Update(r.config)
}

// SanitizeGitRemote 清除 Git Remote URL 中的明文用户信息/凭据（如 https://user:token@host/repo.git）。
func SanitizeGitRemote(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if parsed, err := url.Parse(trimmed); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		if parsed.User == nil {
			return trimmed
		}
		parsed.User = nil
		return parsed.String()
	}
	// 当凭据含未转义特殊字符（如 %、@、[、]、^、空格）导致 url.Parse 失败时，
	// 对带 "://" 的 URL 手动剥离 authority 段至最后一个 "@" 的全部 userinfo，同时保留 SCP 风格地址不变。
	schemeIdx := strings.Index(trimmed, "://")
	if schemeIdx <= 0 {
		return trimmed
	}
	restStart := schemeIdx + len("://")
	rest := trimmed[restStart:]
	authEnd := len(rest)
	if idx := strings.IndexAny(rest, "/?#"); idx >= 0 {
		authEnd = idx
	}
	authority := rest[:authEnd]
	atIdx := strings.LastIndex(authority, "@")
	if atIdx < 0 {
		return trimmed
	}
	return trimmed[:restStart] + authority[atIdx+1:] + rest[authEnd:]
}

// SetGitRemote 设置 Git Remote（落盘前自动剥离 URL 中的明文凭据）。
func (r *Repository) SetGitRemote(gitRemote string) error {
	r.config.Project.GitRemote = SanitizeGitRemote(gitRemote)
	return r.Update(r.config)
}

// SetRootPath 设置根路径
func (r *Repository) SetRootPath(rootPath string) error {
	r.config.Project.RootPath = rootPath
	return r.Update(r.config)
}

// SetLocale 设置工具输出、配置模板和 seed context 模板语言。
func (r *Repository) SetLocale(locale string) error {
	r.config.Project.Locale = locale
	return r.Update(r.config)
}

// SetSkillsLocale 设置 AI 输出、沉淀内容和生成 Skills 使用的语言。
func (r *Repository) SetSkillsLocale(locale string) error {
	r.config.Skills.Locale = locale
	return r.Update(r.config)
}

// SetWorkspaceConfig 设置工作区配置
func (r *Repository) SetWorkspaceConfig(workspace WorkspaceConfig) error {
	r.config.Workspace = workspace
	return r.Update(r.config)
}
