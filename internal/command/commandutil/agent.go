package commandutil

import (
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/i18n"
)

// MissingAPIKeyError 表示当前 LLM 厂商缺少可用凭据。
type MissingAPIKeyError struct {
	Agent string
}

func (e *MissingAPIKeyError) Error() string {
	return i18n.GetWithParams("AgentNotAvailable", map[string]interface{}{"Agent": e.Agent})
}

// UIErrorDetail 提供结构化终端错误块信息。
func (e *MissingAPIKeyError) UIErrorDetail() (title, cause, diagnostics string, hints []string) {
	return i18n.GetWithParams("UIErrorTitleMissingAPIKeyAgent", map[string]interface{}{"Agent": e.Agent}),
		i18n.GetWithParams("UIErrorCauseMissingAPIKey", map[string]interface{}{"Agent": e.Agent}),
		"",
		[]string{
			i18n.Get("UIErrorHintMissingAPIKeyAuth"),
			i18n.Get("UIErrorHintMissingAPIKeyLocalOnly"),
		}
}

// RequireAgentAvailable 在命令调用不可用的 AI Agent 前提前失败。
func RequireAgentAvailable(cont *container.Container) error {
	if cont != nil && cont.Agent != nil {
		if cont.Agent.IsAvailable() {
			return nil
		}
		if errProvider, ok := cont.Agent.(interface{ AvailabilityError() error }); ok {
			if err := errProvider.AvailabilityError(); err != nil {
				return err
			}
		}
	}
	return &MissingAPIKeyError{Agent: configuredAgentName(cont)}
}

func configuredAgentName(cont *container.Container) string {
	if cont == nil {
		return "llm"
	}
	if cont.Agent != nil {
		return cont.Agent.Name()
	}
	if cont.ConfigRepo != nil {
		if name := cont.ConfigRepo.GetEffectiveLLMProvider(); name != "" {
			return name
		}
	}
	return "llm"
}
