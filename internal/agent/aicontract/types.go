package aicontract

// CodeLocationOutput 是 AI 输出中的最小可维护代码位置契约。
type CodeLocationOutput struct {
	CurrentLocation string `json:"current_location" jsonschema:"required,example=src/component/file.ext:140" jsonschema_description:"repository-relative source file and 1-based line in the format src/component/file.ext:140"`
}

// EvidenceLocationOutput 描述模式对应的源码证据位置。
type EvidenceLocationOutput struct {
	Path        string  `json:"path,omitempty" jsonschema_description:"relative/file/path"`
	Line        int     `json:"line,omitempty" jsonschema:"minimum=1" jsonschema_description:"single 1-based line number"`
	Symbol      string  `json:"symbol,omitempty" jsonschema_description:"real function, method, component, route, type, class, interface, struct, enum, trait, protocol, module, object, or file name"`
	Kind        string  `json:"kind,omitempty" jsonschema:"enum=function,enum=func,enum=method,enum=component,enum=route,enum=type,enum=class,enum=interface,enum=struct,enum=enum,enum=trait,enum=protocol,enum=module,enum=object,enum=file" jsonschema_description:"canonical source symbol kind; omit when unknown"`
	Description string  `json:"description,omitempty" jsonschema_description:"how this location supports the pattern"`
	Confidence  float64 `json:"confidence,omitempty" jsonschema:"minimum=0,maximum=1" jsonschema_description:"0.0-1.0"`
}

// DiffAnchorOutput 描述增量学习候选所依据的当前源码路径。
type DiffAnchorOutput struct {
	Path        string `json:"path" jsonschema_description:"repository-relative changed file path from this evidence focus"`
	Line        int    `json:"line,omitempty" jsonschema:"minimum=1" jsonschema_description:"1-based line in the changed file when available"`
	Symbol      string `json:"symbol,omitempty" jsonschema_description:"changed function, method, type, config key, state, or route term when available"`
	ChangeKind  string `json:"change_kind" jsonschema:"enum=present,enum=deleted" jsonschema_description:"present for current source, deleted for removed source"`
	Description string `json:"description" jsonschema_description:"current source fact or verified absence supporting the decision"`
}

// BusinessMethodOutput 描述可路由、可复用的能力入口。
// 字段名沿用 business_method 契约，语义覆盖产品/领域行为、交互动作、任务、适配器和工具入口。
type BusinessMethodOutput struct {
	Name          string             `json:"name" jsonschema_description:"qualified code identifier only; do not put a signature in this field"`
	CodeLocation  CodeLocationOutput `json:"code_location" jsonschema_description:"object containing current_location; never output code_location as a single string"`
	Description   string             `json:"description" jsonschema_description:"capability and boundary supported by source evidence"`
	Usage         string             `json:"usage" jsonschema_description:"applicability and when to locate or call this canonical reusable entry"`
	Type          string             `json:"type" jsonschema:"enum=domain,enum=common" jsonschema_description:"domain|common"`
	Function      string             `json:"function" jsonschema_description:"complete signature with parameters and return types"`
	Prerequisites string             `json:"prerequisites" jsonschema_description:"required setup or dependencies as one string"`
	Returns       string             `json:"returns" jsonschema_description:"return values and error semantics as one string"`
}

// PatternOutput 是所有模式学习类 prompt 的基础输出契约。
type PatternOutput struct {
	ID                string                   `json:"id" jsonschema_description:"kebab-case-id"`
	Name              string                   `json:"name" jsonschema_description:"pattern name"`
	Category          string                   `json:"category" jsonschema:"enum=naming,enum=error,enum=structure,enum=concurrency,enum=business,enum=api,enum=database,enum=utils,enum=middleware,enum=config" jsonschema_description:"one allowed category key; business means product/domain behavior, api means interface/contract/message/event/adapter, database means state/storage/persistence/cache, middleware means interception/pipeline/filter/hook processing"`
	Description       string                   `json:"description" jsonschema_description:"source-backed problem or capability, matching triggers, observed behavior, and applicability boundary; for multiple evidence locations include only behavior every location proves"`
	GoodExample       string                   `json:"good_example" jsonschema_description:"source-backed code evidence as an escaped JSON string"`
	BadExample        string                   `json:"bad_example" jsonschema_description:"common mistake to avoid or empty string"`
	Rule              string                   `json:"rule" jsonschema_description:"non-mandatory reuse guidance naming verified existing entries or boundaries to prefer and when extension is appropriate; never generalize beyond source evidence"`
	Confidence        float64                  `json:"confidence" jsonschema:"minimum=0,maximum=1" jsonschema_description:"0.0-1.0"`
	Frequency         int                      `json:"frequency" jsonschema:"minimum=1" jsonschema_description:"positive integer occurrence count"`
	ScopePath         string                   `json:"scope_path,omitempty" jsonschema_description:"stable repository-relative ownership scope for routing; omit when evidence does not establish one"`
	KnowledgeFlags    []string                 `json:"knowledge_flags" jsonschema:"enum=operational_risk" jsonschema_description:"reviewable evidence-based flags; use operational_risk only for irreversible, privileged, state/resource-changing, or externally visible behavior; otherwise return an empty array"`
	EvidenceLocations []EvidenceLocationOutput `json:"evidence_locations,omitempty" jsonschema_description:"minimum source-backed implementation chain needed for correct reuse"`
	BusinessMethod    *BusinessMethodOutput    `json:"business_method,omitempty" jsonschema_description:"legacy field name for a canonical reusable capability entry with verified name, repository-relative location, complete signature or concrete declaration, prerequisites, return/error/result semantics, and source-backed usage; include for product/domain behavior, UI/CLI/system actions, orchestration, adapters, jobs/tasks, resolvers, declarative entries, or common utilities when directly verified, otherwise null"`
}

type ProfileRefreshRecommendationOutput struct {
	Needed bool   `json:"needed" jsonschema_description:"true only when broad structure or technology changes require full refresh"`
	Reason string `json:"reason,omitempty" jsonschema_description:"reason when refresh is needed"`
}

type AnalyzeCurrentCodebaseBatchOutput struct {
	Assessment string                              `json:"assessment,omitempty" jsonschema:"enum=resolved,enum=unresolved" jsonschema_description:"required for automatic semantic supplementation: resolved only if supplied evidence supports a decision; unresolved when evidence is insufficient"`
	Focuses    []AnalyzeCurrentEvidenceFocusOutput `json:"focuses" jsonschema_description:"one result object for every evidenced input learning focus"`
}

type AnalyzeCurrentEvidenceFocusOutput struct {
	FocusID                   string                              `json:"focus_id" jsonschema_description:"input learning focus id"`
	FocusName                 string                              `json:"focus_name" jsonschema_description:"input learning focus name"`
	Patterns                  []PatternOutput                     `json:"patterns" jsonschema_description:"candidate patterns for this learning focus"`
	ProfileRefreshRecommended *ProfileRefreshRecommendationOutput `json:"profile_refresh_recommended" jsonschema_description:"whether this learning focus indicates a full profile refresh"`
}

type KnowledgeChangeOutput struct {
	FocusAction   string             `json:"focus_action" jsonschema:"enum=existing,enum=extend,enum=new,enum=no_change" jsonschema_description:"how current source relates to the listed learning focus"`
	FocusID       string             `json:"focus_id" jsonschema_description:"exact input learning focus id this decision belongs to"`
	FocusName     string             `json:"focus_name,omitempty" jsonschema_description:"matched or proposed learning focus name"`
	PatternAction string             `json:"pattern_action" jsonschema:"enum=add,enum=update,enum=reinforce,enum=retire,enum=no_change" jsonschema_description:"how current source changes stored knowledge"`
	PatternID     string             `json:"pattern_id,omitempty" jsonschema_description:"existing pattern id for update, reinforce, retire, or proposed id for add"`
	Proposal      *PatternOutput     `json:"proposal,omitempty" jsonschema_description:"candidate pattern only for add, update, or reinforce; omit for no_change or retire without source-backed replacement"`
	Anchors       []DiffAnchorOutput `json:"anchors" jsonschema_description:"listed source paths supporting this knowledge change"`
	Reason        string             `json:"reason" jsonschema_description:"why this action follows from current source evidence and related stored knowledge"`
}

type AnalyzeCurrentDeltaBatchOutput struct {
	Assessment                string                              `json:"assessment,omitempty" jsonschema:"enum=resolved,enum=unresolved" jsonschema_description:"required for automatic semantic supplementation: resolved only if supplied evidence supports a decision; unresolved when evidence is insufficient"`
	KnowledgeChanges          []KnowledgeChangeOutput             `json:"knowledge_changes" jsonschema_description:"source-backed knowledge changes; do not output ordinary inventory patterns"`
	ProfileRefreshRecommended *ProfileRefreshRecommendationOutput `json:"profile_refresh_recommended" jsonschema_description:"true only when broad structure or technology changes require full refresh"`
}

type PatternNormalizationOutput struct {
	ID          string   `json:"id" jsonschema_description:"stable kebab-case canonical pattern id; prefer an existing id when updating or replacing related existing knowledge"`
	Name        string   `json:"name" jsonschema_description:"short canonical pattern name"`
	Category    string   `json:"category" jsonschema:"enum=naming,enum=error,enum=structure,enum=concurrency,enum=business,enum=api,enum=database,enum=utils,enum=middleware,enum=config" jsonschema_description:"one allowed category key"`
	Description string   `json:"description" jsonschema_description:"compact source-backed applicability boundary shared by every source id"`
	Rule        string   `json:"rule" jsonschema_description:"non-mandatory reuse guidance"`
	Confidence  float64  `json:"confidence" jsonschema:"minimum=0,maximum=1" jsonschema_description:"0.0-1.0"`
	SourceIDs   []string `json:"source_ids" jsonschema_description:"unique candidate or related existing pattern ids represented by this canonical pattern; use only ids from the supplied inputs"`
}

type PatternDropOutput struct {
	ID         string `json:"id" jsonschema_description:"candidate pattern id that should not be stored"`
	ReasonCode string `json:"reason_code" jsonschema:"enum=exact_duplicate,enum=unsupported_evidence,enum=contradictory,enum=unsafe_guidance,enum=no_routeable_value,enum=low_signal_boilerplate,enum=overfiltered_source_backed" jsonschema_description:"structured drop reason"`
	Reason     string `json:"reason" jsonschema_description:"brief reason"`
}

type NormalizePatternsOutput struct {
	Patterns []PatternNormalizationOutput `json:"patterns" jsonschema_description:"canonical merged patterns"`
	Dropped  []PatternDropOutput          `json:"dropped" jsonschema_description:"candidate patterns intentionally dropped"`
}

// OptimizedContentOutput 是用户维护资源经 Agent 整理后的输出契约。
type OptimizedContentOutput struct {
	Content    string   `json:"content" jsonschema_description:"complete Markdown content preserving the user's intent and authority"`
	Summary    string   `json:"summary,omitempty" jsonschema_description:"short routing-oriented purpose summary; do not add new facts or obligations"`
	RouteTerms []string `json:"route_terms,omitempty" jsonschema_description:"small set of concrete request terms for navigation only; do not imply permission or scope"`
}
