package patternnorm

import (
	"context"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

// ReviewCurrentKnowledge 对一个完整证据焦点的候选知识执行本地确定性校验。
func (s *Service) ReviewCurrentKnowledge(_ context.Context, req ReviewRequest) ([]domain.Pattern, error) {
	return validateReviewedCandidatesLocally(s.prepareCurrentCandidates(req.Candidates)), nil
}

// reviewedBusinessMethod 只保留可完整投影为能力入口的审查补充。
// 能力入口是可选索引，字段不完整时不能影响已验证知识的准入。
func reviewedBusinessMethod(method *domain.BusinessMethod) *domain.BusinessMethod {
	if method == nil {
		return nil
	}
	method = cloneBusinessMethod(method)
	if !domain.IsRouteableBusinessMethod(*method) || (method.Type != "domain" && method.Type != "common") {
		return nil
	}
	if pathx.CleanEvidenceLocationPath(method.DisplayLocation()) == "" {
		return nil
	}
	return method
}
