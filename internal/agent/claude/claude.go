package claude

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/agent/parser"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	promptloader "github.com/silaswei-io/skills-seed/internal/prompts"
)

// ClaudeAgent 实现模型代理
type ClaudeAgent struct {
	commandPath      string
	timeout          time.Duration
	promptLoader     promptloader.Renderer
	allowUserPlugins bool
	retryCfg         config.RetryConfig
	runtime          config.AgentRuntimeOptions
}

// New 创建代理
func New(commandPath string, timeout time.Duration, loader *promptloader.Loader, allowUserPlugins bool, retryCfg config.RetryConfig, runtime config.AgentRuntimeOptions) *ClaudeAgent {
	if commandPath == "" {
		commandPath = "claude"
	}
	if timeout == 0 {
		timeout = 60 * time.Second
	}

	return &ClaudeAgent{
		commandPath:      commandPath,
		timeout:          timeout,
		promptLoader:     loader,
		allowUserPlugins: allowUserPlugins,
		retryCfg:         retryCfg,
		runtime:          runtime,
	}
}

// Name 返回代理名称
func (c *ClaudeAgent) Name() string {
	return "claude"
}

// IsAvailable 检查代理是否可用
func (c *ClaudeAgent) IsAvailable() bool {
	_, err := exec.LookPath(c.commandPath)
	return err == nil
}

// OptimizeWorkflow 整理用户提供的工作流内容。
func (c *ClaudeAgent) OptimizeWorkflow(ctx context.Context, req *agent.OptimizeWorkflowRequest) (*agent.OptimizeContentResult, error) {
	return c.optimizeContent(ctx, "OptimizeWorkflow", "core-workflow-optimize", req, aicontract.ContractOptimizeWorkflow,
		"AgentRenderOptimizeWorkflowPromptFailed", "AgentOptimizeWorkflowFailed")
}

// OptimizeRule 在当前项目边界内润色用户权威规则。
func (c *ClaudeAgent) OptimizeRule(ctx context.Context, req *agent.OptimizeRuleRequest) (*agent.OptimizeContentResult, error) {
	return c.optimizeContent(ctx, "OptimizeRule", "core-rule-optimize", req, aicontract.ContractOptimizeRule,
		"AgentRenderOptimizeRulePromptFailed", "AgentOptimizeRuleFailed")
}

func (c *ClaudeAgent) optimizeContent(ctx context.Context, operation, promptName string, data interface{}, contract, renderError, callError string) (*agent.OptimizeContentResult, error) {
	prompt, err := c.promptLoader.RenderForRuntimeTask(promptName, data, promptloader.RuntimeTask{
		StructuredOutput: strings.TrimSpace(contract) != "",
	})
	if err != nil || prompt == "" {
		return nil, errors.New(i18n.Get(renderError))
	}
	output, err := c.callClaude(ctx, operation, prompt, contract)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get(callError), err)
	}
	result, err := parser.ParseOptimizeContentResult(output)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("AgentParseResultFailed"), err)
	}
	return result, nil
}
