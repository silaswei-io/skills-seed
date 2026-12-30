package generator

import (
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/skillgen"
)

// referenceDocSpec 定义单份按需参考文档的单一权威渲染规格。
// 所有参考页（entries / constraints / architecture / idl-contracts / bindings-summary）统一通过该管线
// 预渲染并经过 skilloutput.IsMicroReferenceMarkdown 门禁判定，杜绝绕过微文件护栏或双模板漂移。
type referenceDocSpec struct {
	OutputPath     string
	TemplateSource skillgen.TemplateKind
	TemplateName   string
	Data           any
	TitleKey       string
	DescriptionKey string
}

// evaluateReferenceDoc 预渲染单份参考文档并判定是否独立落盘或同源无损内联。
func (b *planBuilder) evaluateReferenceDoc(spec referenceDocSpec) (skilloutput.ReferenceDocDecision, error) {
	rendered, err := b.renderReferenceSpec(spec)
	if err != nil {
		return skilloutput.ReferenceDocDecision{}, err
	}
	return skilloutput.EvaluateReferenceDoc(rendered), nil
}

func (b *planBuilder) renderReferenceSpec(spec referenceDocSpec) (string, error) {
	switch spec.TemplateSource {
	case skillgen.RelativeTemplate:
		return b.skillsLoader.RenderRelative(spec.TemplateName, spec.Data)
	default:
		return b.skillsLoader.Render(spec.TemplateName, spec.Data)
	}
}
