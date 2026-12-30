package auth

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/agent/llm"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// WizardOptions 控制交互式凭据向导的行为，支持在测试中注入探针与 TTY 判定。
type WizardOptions struct {
	AllowSkip       bool
	SkipVerify      bool
	DefaultProvider string
	DefaultBaseURL  string
	DefaultModel    string
	Probe           func(context.Context, config.ResolvedLLMConfig) (llm.ProbeResult, error)
	IsTTY           func(io.Reader) bool
}

// Cmd 返回 auth 顶层命令及其 set/status/clear 子命令。
func Cmd() *cobra.Command {
	return NewCmd(WizardOptions{})
}

// NewCmd 创建可注入选项的 auth 命令（便于单测替换探针与 TTY 检测）。
func NewCmd(wizardOpts WizardOptions) *cobra.Command {
	var noVerify bool
	authCmd := &cobra.Command{
		Use:     "auth",
		Short:   i18n.Get("AuthShort"),
		Long:    i18n.Get("AuthLongDesc"),
		Example: i18n.Get("AuthExample"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := wizardOpts
			opts.SkipVerify = noVerify
			_, err := RunInteractiveWizard(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), opts)
			return err
		},
	}
	authCmd.Flags().BoolVar(&noVerify, "no-verify", false, i18n.Get("AuthFlagNoVerify"))

	authCmd.AddCommand(setCmd(wizardOpts.Probe))
	authCmd.AddCommand(statusCmd())
	authCmd.AddCommand(clearCmd())
	return authCmd
}

func setCmd(probeFn func(context.Context, config.ResolvedLLMConfig) (llm.ProbeResult, error)) *cobra.Command {
	var (
		provider        string
		apiKey          string
		baseURL         string
		model           string
		parallelism     int
		reasoningEffort string
		verify          bool
	)
	cmd := &cobra.Command{
		Use:     "set",
		Short:   i18n.Get("AuthSetShort"),
		Long:    i18n.Get("AuthSetLongDesc"),
		Example: i18n.Get("AuthSetExample"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			existing, err := config.LoadGlobalConfig()
			if err != nil {
				return err
			}
			next := *existing
			if cmd.Flags().Changed("provider") {
				next.LLM.Provider = config.NormalizeLLMProvider(provider)
			}
			if cmd.Flags().Changed("base-url") {
				next.LLM.BaseURL = strings.TrimSpace(baseURL)
			}
			if cmd.Flags().Changed("model") {
				next.LLM.Model = strings.TrimSpace(model)
			}
			if cmd.Flags().Changed("api-key") {
				next.LLM.APIKey = strings.TrimSpace(apiKey)
			}
			if cmd.Flags().Changed("parallelism") {
				if parallelism < 0 {
					return fmt.Errorf("%s", i18n.Get("AuthParallelismInvalid"))
				}
				next.LLM.Parallelism = parallelism
			}
			if cmd.Flags().Changed("reasoning-effort") {
				normalized := config.NormalizeLLMReasoningEffort(reasoningEffort)
				if normalized == "-" {
					normalized = ""
				}
				if err := config.ValidateLLMReasoningEffort(normalized); err != nil {
					return fmt.Errorf("%s", i18n.Get("AuthReasoningEffortInvalid"))
				}
				next.LLM.ReasoningEffort = normalized
			}

			if strings.TrimSpace(next.LLM.Provider) == "" {
				return fmt.Errorf("%s", i18n.Get("AuthProviderRequired"))
			}
			if err := config.ValidateLLMProvider(next.LLM.Provider); err != nil {
				return err
			}
			if err := config.ValidateLLMBaseURL(next.LLM.BaseURL); err != nil {
				return err
			}
			resolvedCandidate := config.ResolvedLLMConfig{
				Provider:        next.LLM.Provider,
				APIKey:          next.LLM.APIKey,
				BaseURL:         next.LLM.BaseURL,
				Model:           next.LLM.Model,
				MaxTokens:       next.LLM.MaxTokens,
				ReasoningEffort: next.LLM.ReasoningEffort,
			}
			if resolvedCandidate.Model == "" {
				resolvedCandidate.Model = config.DefaultModelForProvider(resolvedCandidate.Provider)
			}
			if !resolvedCandidate.HasCredentials() {
				return fmt.Errorf("%s", i18n.Get("AuthAPIKeyRequired"))
			}

			if verify {
				probe := probeFn
				if probe == nil {
					probe = llm.Probe
				}
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), i18n.GetWithParams("AuthProbing", map[string]interface{}{
					"Provider": resolvedCandidate.Provider,
					"Model":    resolvedCandidate.Model,
				})); err != nil {
					return err
				}
				res, probeErr := probe(cmd.Context(), resolvedCandidate)
				if probeErr != nil {
					return fmt.Errorf("%s: %w", i18n.Get("AuthProbeFailed"), probeErr)
				}
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), i18n.GetWithParams("AuthProbeSuccess", map[string]interface{}{
					"Provider": res.Provider,
					"Model":    res.Model,
					"Duration": res.Duration.Round(1e6).String(),
				})); err != nil {
					return err
				}
			}

			if err := config.SaveGlobalConfig(&next); err != nil {
				return err
			}
			path, _ := config.GlobalConfigPath()
			masked := config.MaskAPIKey(next.LLM.APIKey)
			if masked == "" {
				masked = i18n.Get("AuthKeyNotSet")
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.GetWithParams("AuthSaved", map[string]interface{}{
				"Path":     path,
				"Provider": next.LLM.Provider,
				"Model":    resolvedCandidate.Model,
				"APIKey":   masked,
			}))
			return err
		},
	}

	cmd.Flags().StringVar(&provider, "provider", "", i18n.Get("AuthFlagProvider"))
	cmd.Flags().StringVar(&apiKey, "api-key", "", i18n.Get("AuthFlagAPIKey"))
	cmd.Flags().StringVar(&baseURL, "base-url", "", i18n.Get("AuthFlagBaseURL"))
	cmd.Flags().StringVar(&model, "model", "", i18n.Get("AuthFlagModel"))
	cmd.Flags().IntVar(&parallelism, "parallelism", 0, i18n.Get("AuthFlagParallelism"))
	cmd.Flags().StringVar(&reasoningEffort, "reasoning-effort", "", i18n.Get("AuthFlagReasoningEffort"))
	cmd.Flags().BoolVar(&verify, "verify", false, i18n.Get("AuthFlagVerify"))
	return cmd
}

func statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "status",
		Short:   i18n.Get("AuthStatusShort"),
		Long:    i18n.Get("AuthStatusLongDesc"),
		Example: i18n.Get("AuthStatusExample"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return renderAuthStatus(cmd.OutOrStdout())
		},
	}
}

func clearCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "clear",
		Short:   i18n.Get("AuthClearShort"),
		Long:    i18n.Get("AuthClearLongDesc"),
		Example: i18n.Get("AuthClearExample"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := config.GlobalConfigPath()
			if err != nil {
				return err
			}
			if err := config.ClearGlobalConfigAt(path); err != nil {
				return err
			}
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), i18n.GetWithParams("AuthCleared", map[string]interface{}{
				"Path": path,
			})); err != nil {
				return err
			}
			resolved := config.ResolveLLMConfig(config.LLMConfig{}, nil, os.LookupEnv)
			if resolved.HasCredentials() {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), i18n.GetWithParams("AuthClearEnvStillActive", map[string]interface{}{
					"Source": resolved.APIKeySource,
				}))
			}
			return nil
		},
	}
}

func renderAuthStatus(out io.Writer) error {
	globalPath, err := config.GlobalConfigPath()
	if err != nil {
		return err
	}
	globalCfg, err := config.LoadGlobalConfigFrom(globalPath)
	if err != nil {
		return err
	}

	var projectLLM config.LLMConfig
	if seedPath, findErr := projectpath.FindSeedPath(); findErr == nil && seedPath != "" && !projectpath.IsGlobalConfigDir(seedPath) {
		if cfg, loadErr := projectpath.LoadConfig(seedPath); loadErr == nil && cfg != nil {
			projectLLM = cfg.LLM
		}
	}

	resolved := config.ResolveLLMConfig(projectLLM, globalCfg, os.LookupEnv)

	p := ui.NewPalette(out)
	fileMeta := "(" + i18n.Get("AuthGlobalFileMissing") + ")"
	if info, statErr := os.Stat(globalPath); statErr == nil {
		perm := info.Mode().Perm()
		permText := fmt.Sprintf("%04o", perm)
		if perm&0o077 != 0 {
			permText += " · " + i18n.Get("AuthGlobalFilePermWarn")
		}
		fileMeta = "(" + permText + ")"
	}

	providerVal, providerMeta := splitValueAndSource(resolved.Provider, resolved.ProviderSource, p.Dim(i18n.Get("AuthStatusUnconfigured")))
	modelVal, modelMeta := splitValueAndSource(resolved.Model, resolved.ModelSource, p.Dim(i18n.Get("AuthStatusUnconfigured")))
	maskedKey := config.MaskAPIKey(resolved.APIKey)
	if maskedKey == "" && resolved.HasCredentials() {
		maskedKey = i18n.Get("AuthKeyNotRequiredLocal")
	}
	keyVal, keyMeta := splitValueAndSource(maskedKey, resolved.APIKeySource, p.Dim(i18n.Get("AuthKeyNotSet")))
	readyState := p.IconDot() + " " + p.Dim(i18n.Get("AuthStateNotReady"))
	if resolved.HasCredentials() {
		readyState = p.IconOK() + " " + p.Success(i18n.Get("AuthStateReady"))
	}

	parallelismVal, parallelismMeta := splitValueAndSource(strconv.Itoa(resolved.EffectiveParallelism()), resolved.ParallelismSource, "")
	reasoningVal, reasoningMeta := splitValueAndSource(resolved.EffectiveReasoningEffort(), resolved.ReasoningEffortSource, "")

	if err := ui.WriteHeader(out, i18n.Get("AuthStatusHeader"), ""); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out); err != nil {
		return err
	}

	rows := []ui.KVRow{
		{Key: i18n.Get("AuthStatusFieldReady"), Value: readyState},
		{Key: i18n.Get("AuthStatusFieldGlobalFile"), Value: globalPath, Meta: fileMeta},
		{Key: i18n.Get("AuthStatusFieldProvider"), Value: providerVal, Meta: providerMeta},
		{Key: i18n.Get("AuthStatusFieldModel"), Value: modelVal, Meta: modelMeta},
		{Key: i18n.Get("AuthStatusFieldAPIKey"), Value: keyVal, Meta: keyMeta},
		{Key: i18n.Get("AuthStatusFieldParallelism"), Value: parallelismVal, Meta: parallelismMeta},
		{Key: i18n.Get("AuthStatusFieldReasoningEffort"), Value: reasoningVal, Meta: reasoningMeta},
	}
	if resolved.BaseURL != "" {
		baseURLVal, baseURLMeta := splitValueAndSource(config.RedactURL(resolved.BaseURL), resolved.BaseURLSource, "")
		rows = append(rows, ui.KVRow{
			Key:   i18n.Get("AuthStatusFieldBaseURL"),
			Value: baseURLVal,
			Meta:  baseURLMeta,
		})
	}
	return (ui.KVTable{Indent: "  ", Gap: 2, Rows: rows}).Render(out)
}

func splitValueAndSource(value, source, fallback string) (string, string) {
	if strings.TrimSpace(value) == "" {
		return fallback, ""
	}
	if strings.TrimSpace(source) == "" {
		return value, ""
	}
	return value, "(" + source + ")"
}

// IsInteractiveReader 判断输入流是否为交互式终端。
func IsInteractiveReader(r io.Reader) bool {
	if f, ok := r.(*os.File); ok {
		return term.IsTerminal(int(f.Fd()))
	}
	return false
}

// RunInteractiveWizard 运行交互式全局 LLM 凭据配置向导，写入 ~/.skills-seed/config.yaml (0600)。
// 返回 true 表示已保存凭据，false 表示用户选择跳过或取消。
func RunInteractiveWizard(ctx context.Context, in io.Reader, out io.Writer, opts WizardOptions) (bool, error) {
	isTTY := opts.IsTTY
	if isTTY == nil {
		isTTY = IsInteractiveReader
	}
	if !isTTY(in) {
		if opts.AllowSkip {
			return false, nil
		}
		return false, fmt.Errorf("%s", i18n.Get("AuthInteractiveRequiresTTY"))
	}

	reader := bufio.NewReader(in)
	if opts.AllowSkip {
		answer, err := promptLine(reader, out, i18n.Get("AuthWizardInitPrompt"))
		if err != nil {
			return false, err
		}
		if !isAffirmative(answer) {
			return false, nil
		}
	}

	existing, err := config.LoadGlobalConfig()
	if err != nil {
		return false, err
	}

	defaultProvider := config.NormalizeLLMProvider(opts.DefaultProvider)
	if defaultProvider == "" {
		defaultProvider = existing.LLM.Provider
	}
	if defaultProvider == "" {
		defaultProvider = config.ProviderOpenAI
	}

	if _, err := fmt.Fprintln(out, i18n.Get("AuthWizardHeader")); err != nil {
		return false, err
	}
	if _, err := fmt.Fprintln(out, i18n.Get("AuthWizardProviderChoices")); err != nil {
		return false, err
	}

	providerInput, err := promptLine(reader, out, i18n.GetWithParams("AuthWizardProviderPrompt", map[string]interface{}{
		"Default": defaultProvider,
	}))
	if err != nil {
		return false, err
	}
	provider := parseProviderSelection(providerInput, defaultProvider)
	if err := config.ValidateLLMProvider(provider); err != nil {
		return false, err
	}

	defaultBaseURL := strings.TrimSpace(opts.DefaultBaseURL)
	if defaultBaseURL == "" && (existing.LLM.Provider == "" || existing.LLM.Provider == provider) {
		defaultBaseURL = existing.LLM.BaseURL
	}
	baseURLInput, err := promptLine(reader, out, i18n.GetWithParams("AuthWizardBaseURLPrompt", map[string]interface{}{
		"Default": config.RedactURL(defaultBaseURL),
	}))
	if err != nil {
		return false, err
	}
	baseURL := strings.TrimSpace(baseURLInput)
	if baseURL == "" {
		baseURL = defaultBaseURL
	} else if baseURL == "-" {
		baseURL = ""
	}
	if err := config.ValidateLLMBaseURL(baseURL); err != nil {
		return false, err
	}

	defaultModel := strings.TrimSpace(opts.DefaultModel)
	if defaultModel == "" && (existing.LLM.Provider == "" || existing.LLM.Provider == provider) {
		defaultModel = existing.LLM.Model
	}
	if defaultModel == "" {
		defaultModel = config.DefaultModelForProvider(provider)
	}
	modelInput, err := promptLine(reader, out, i18n.GetWithParams("AuthWizardModelPrompt", map[string]interface{}{
		"Default": defaultModel,
	}))
	if err != nil {
		return false, err
	}
	model := strings.TrimSpace(modelInput)
	if model == "" {
		model = defaultModel
	}

	defaultParallelism := existing.LLM.Parallelism
	if defaultParallelism <= 0 {
		defaultParallelism = config.DefaultLLMParallelism
	}
	parallelismInput, err := promptLine(reader, out, i18n.GetWithParams("AuthWizardParallelismPrompt", map[string]interface{}{
		"Default": defaultParallelism,
	}))
	if err != nil {
		return false, err
	}
	parallelism := defaultParallelism
	if trimmed := strings.TrimSpace(parallelismInput); trimmed != "" {
		parsed, parseErr := strconv.Atoi(trimmed)
		if parseErr != nil || parsed <= 0 {
			return false, fmt.Errorf("%s", i18n.Get("AuthParallelismInvalid"))
		}
		parallelism = parsed
	}

	defaultReasoningEffort := config.NormalizeLLMReasoningEffort(existing.LLM.ReasoningEffort)
	if !config.IsSupportedLLMReasoningEffort(defaultReasoningEffort) {
		defaultReasoningEffort = config.DefaultLLMReasoningEffort
	}
	reasoningEffortInput, err := promptLine(reader, out, i18n.GetWithParams("AuthWizardReasoningEffortPrompt", map[string]interface{}{
		"Default": defaultReasoningEffort,
	}))
	if err != nil {
		return false, err
	}
	reasoningEffort := defaultReasoningEffort
	if trimmed := config.NormalizeLLMReasoningEffort(reasoningEffortInput); trimmed != "" {
		if !config.IsSupportedLLMReasoningEffort(trimmed) {
			return false, fmt.Errorf("%s", i18n.Get("AuthReasoningEffortInvalid"))
		}
		reasoningEffort = trimmed
	}

	apiKey, err := promptSecret(in, reader, out, i18n.Get("AuthWizardAPIKeyPrompt"))
	if err != nil {
		return false, err
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" && existing.LLM.Provider == provider {
		apiKey = existing.LLM.APIKey
	}

	candidate := config.ResolvedLLMConfig{
		Provider:        provider,
		APIKey:          apiKey,
		BaseURL:         baseURL,
		Model:           model,
		MaxTokens:       existing.LLM.MaxTokens,
		ReasoningEffort: reasoningEffort,
	}
	if !candidate.HasCredentials() {
		return false, fmt.Errorf("%s", i18n.Get("AuthAPIKeyRequired"))
	}

	if !opts.SkipVerify {
		probe := opts.Probe
		if probe == nil {
			probe = llm.Probe
		}
		if _, err := fmt.Fprintln(out, i18n.GetWithParams("AuthProbing", map[string]interface{}{
			"Provider": candidate.Provider,
			"Model":    candidate.Model,
		})); err != nil {
			return false, err
		}
		res, probeErr := probe(ctx, candidate)
		if probeErr != nil {
			if _, err := fmt.Fprintf(out, "%s: %v\n", i18n.Get("AuthProbeFailed"), probeErr); err != nil {
				return false, err
			}
			saveAnyway, err := promptLine(reader, out, i18n.Get("AuthWizardSaveAnywayPrompt"))
			if err != nil {
				return false, err
			}
			if !isAffirmative(saveAnyway) {
				return false, nil
			}
		} else {
			if _, err := fmt.Fprintln(out, i18n.GetWithParams("AuthProbeSuccess", map[string]interface{}{
				"Provider": res.Provider,
				"Model":    res.Model,
				"Duration": res.Duration.Round(1e6).String(),
			})); err != nil {
				return false, err
			}
		}
	}

	globalCfg := &config.GlobalConfig{
		LLM: config.GlobalLLMConfig{
			Provider:        provider,
			BaseURL:         baseURL,
			Model:           model,
			APIKey:          apiKey,
			Parallelism:     parallelism,
			MaxTokens:       existing.LLM.MaxTokens,
			ReasoningEffort: reasoningEffort,
		},
	}
	if err := config.SaveGlobalConfig(globalCfg); err != nil {
		return false, err
	}
	path, _ := config.GlobalConfigPath()
	masked := config.MaskAPIKey(apiKey)
	if masked == "" {
		masked = i18n.Get("AuthKeyNotRequiredLocal")
	}
	if _, err := fmt.Fprintln(out, i18n.GetWithParams("AuthSaved", map[string]interface{}{
		"Path":     path,
		"Provider": provider,
		"Model":    model,
		"APIKey":   masked,
	})); err != nil {
		return false, err
	}
	return true, nil
}

func parseProviderSelection(input, defaultProvider string) string {
	trimmed := strings.ToLower(strings.TrimSpace(input))
	switch trimmed {
	case "":
		return defaultProvider
	case "1":
		return config.ProviderOpenAI
	case "2":
		return config.ProviderAnthropic
	case "3":
		return config.ProviderGemini
	default:
		return config.NormalizeLLMProvider(trimmed)
	}
}

func promptLine(reader *bufio.Reader, out io.Writer, prompt string) (string, error) {
	if _, err := fmt.Fprint(out, prompt); err != nil {
		return "", err
	}
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func promptSecret(rawIn io.Reader, reader *bufio.Reader, out io.Writer, prompt string) (string, error) {
	if _, err := fmt.Fprint(out, prompt); err != nil {
		return "", err
	}
	if f, ok := rawIn.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		secret, err := term.ReadPassword(int(f.Fd()))
		_, _ = fmt.Fprintln(out)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(secret)), nil
	}
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func isAffirmative(input string) bool {
	switch strings.ToLower(strings.TrimSpace(input)) {
	case "y", "yes":
		return true
	default:
		return false
	}
}
