// Package maintained 提供用户维护学习资源的读取能力。
package maintained

import (
	"context"
	"fmt"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
)

type scopedRulesContextKey struct{}

// WithScopedRules 将适用于当前子项目作用域的工作区级权威规则挂载到运行上下文。
func WithScopedRules(ctx context.Context, rules []domain.Rule) context.Context {
	if ctx == nil || len(rules) == 0 {
		return ctx
	}
	existing := ScopedRulesFromContext(ctx)
	merged := MergeRules(existing, rules)
	return context.WithValue(ctx, scopedRulesContextKey{}, merged)
}

// ScopedRulesFromContext 读取挂载在上下文中的工作区级适用规则副本。
func ScopedRulesFromContext(ctx context.Context) []domain.Rule {
	if ctx == nil {
		return nil
	}
	rules, _ := ctx.Value(scopedRulesContextKey{}).([]domain.Rule)
	if len(rules) == 0 {
		return nil
	}
	return append([]domain.Rule(nil), rules...)
}

// MergeRules 合并本地项目规则与工作区作用域规则，按规则 ID 保序去重（本地规则优先）。
func MergeRules(primary, extra []domain.Rule) []domain.Rule {
	if len(primary) == 0 && len(extra) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(primary)+len(extra))
	out := make([]domain.Rule, 0, len(primary)+len(extra))
	appendUnique := func(items []domain.Rule) {
		for _, r := range items {
			id := strings.TrimSpace(r.ID)
			key := id
			if key == "" {
				key = strings.TrimSpace(r.Name) + "\x00" + strings.TrimSpace(r.Content)
			}
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, r)
		}
	}
	appendUnique(primary)
	appendUnique(extra)
	return out
}

// Snapshot 是一次学习运行可见的完整用户维护资源。
// Rule 约束未来改动；Workflow 负责用户定义的任务过程。
type Snapshot struct {
	Rules     []domain.Rule     `json:"rules,omitempty"`
	Workflows []domain.Workflow `json:"workflows,omitempty"`
}

// Provider 读取持久化的用户维护资源。
type Provider struct {
	rules     domain.RuleRepository
	workflows domain.WorkflowRepository
}

// New 创建用户维护资源提供者。
func New(rules domain.RuleRepository, workflows domain.WorkflowRepository) Provider {
	return Provider{rules: rules, workflows: workflows}
}

// Load 返回完整、稳定排序的资源快照。
func (p Provider) Load() (Snapshot, error) {
	return p.LoadWithContext(context.Background())
}

// LoadWithContext 返回本地持久化资源并合并上下文中携带的工作区作用域权威规则。
func (p Provider) LoadWithContext(ctx context.Context) (Snapshot, error) {
	var snapshot Snapshot
	if p.rules != nil {
		rules, err := p.rules.List()
		if err != nil {
			return Snapshot{}, fmt.Errorf("list user rules: %w", err)
		}
		snapshot.Rules = rules
	}
	if scoped := ScopedRulesFromContext(ctx); len(scoped) > 0 {
		snapshot.Rules = MergeRules(snapshot.Rules, scoped)
	}
	if p.workflows != nil {
		workflows, err := p.workflows.List()
		if err != nil {
			return Snapshot{}, fmt.Errorf("list user workflows: %w", err)
		}
		snapshot.Workflows = workflows
	}
	return snapshot, nil
}
