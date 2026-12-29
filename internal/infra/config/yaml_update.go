package config

import (
	"path"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

func applyConfigNodeValues(root *yaml.Node, cfg *Config) {
	doc := configDocument(root)
	if doc == nil || cfg == nil {
		return
	}

	promoteLineComments(doc)

	setYAMLString(doc, []string{"profile", "name"}, cfg.Project.Name)
	setYAMLString(doc, []string{"profile", "mode"}, cfg.Project.Mode)
	setYAMLString(doc, []string{"profile", "language"}, cfg.Project.Language)
	setYAMLString(doc, []string{"profile", "locale"}, cfg.Project.Locale)
	setYAMLString(doc, []string{"profile", "git_remote"}, cfg.Project.GitRemote)
	setYAMLString(doc, []string{"profile", "root_path"}, cfg.Project.RootPath)
	if cfg.Project.InitializedAt != "" {
		setYAMLString(doc, []string{"profile", "initialized_at"}, cfg.Project.InitializedAt)
	}

	setYAMLWorkspaceConfig(doc, cfg.Workspace)
	setYAMLString(doc, []string{"codegraph", "runtime"}, cfg.CodeGraph.EffectiveRuntime())
	setYAMLString(doc, []string{"semantic", "mode"}, string(cfg.Semantic.EffectiveMode()))
	setYAMLInt(doc, []string{"semantic", "min_exported_delta"}, cfg.Semantic.EffectiveMinExportedDelta())
	removeYAMLMappingKeys(doc, []string{"semantic"}, "agent_review")

	setYAMLString(doc, []string{"learning", "current", "mode"}, string(cfg.Learning.Current.Mode))
	removeYAMLMappingKeys(doc, []string{"learning", "current"}, "local", "scope", "budget", "max_focuses_per_call", "select_relevant_files", "select_relevant_files_min_candidates", "pattern_admission", "structural")
	removeYAMLMappingKeys(doc, nil, "runtime")

	setYAMLString(doc, []string{"llm", "provider"}, cfg.LLM.Provider)
	setYAMLString(doc, []string{"llm", "base_url"}, cfg.LLM.BaseURL)
	setYAMLString(doc, []string{"llm", "model"}, cfg.LLM.Model)
	setYAMLString(doc, []string{"llm", "api_key_env"}, cfg.LLM.APIKeyEnv)
	setYAMLInt(doc, []string{"llm", "timeout"}, cfg.LLM.Timeout)
	setYAMLInt(doc, []string{"llm", "parallelism"}, cfg.LLM.Parallelism)
	setYAMLInt(doc, []string{"llm", "max_tokens"}, cfg.LLM.MaxTokens)
	setYAMLString(doc, []string{"llm", "reasoning_effort"}, cfg.LLM.ReasoningEffort)
	setYAMLInt(doc, []string{"llm", "retry", "max_retries"}, cfg.LLM.Retry.EffectiveMaxRetries())
	setYAMLInt(doc, []string{"llm", "retry", "initial_interval"}, int(cfg.LLM.Retry.EffectiveInitialInterval().Seconds()))
	setYAMLInt(doc, []string{"llm", "retry", "max_interval"}, int(cfg.LLM.Retry.EffectiveMaxInterval().Seconds()))
	removeYAMLMappingKeys(doc, []string{"llm"}, "api_key")
	removeYAMLMappingKeys(doc, nil, "agent")

	skillsNameToSave := cfg.Skills.Name
	if skillsNameToSave == "" && cfg.Skills.legacyOutputPath != "" {
		leaf := path.Base(strings.ReplaceAll(cfg.Skills.legacyOutputPath, `\`, "/"))
		derived := ConfiguredSkillName(cfg.Project, cfg.Skills)
		if leaf != "" && leaf != "." && leaf != "/" && leaf != derived && ValidateSkillsName(leaf) == nil {
			if cfg.Project.Name != "" || leaf != DefaultSkillsFallbackName {
				skillsNameToSave = leaf
			}
		}
	}
	setYAMLString(doc, []string{"skills", "name"}, skillsNameToSave)
	setYAMLString(doc, []string{"skills", "dir"}, EffectiveSkillsDir(cfg.Skills))
	setYAMLStringList(doc, []string{"skills", "links"}, EffectiveSkillsLinks(cfg.Skills))
	setYAMLString(doc, []string{"skills", "locale"}, cfg.Skills.Locale)
	removeYAMLMappingKeys(doc, []string{"skills"}, "target", "paths")

	setYAMLBool(doc, []string{"logging", "enabled"}, cfg.Logging.Enabled)
	setYAMLString(doc, []string{"logging", "level"}, cfg.Logging.Level)
	setYAMLString(doc, []string{"logging", "logs_path"}, cfg.Logging.LogsPath)
	setYAMLInt(doc, []string{"logging", "max_log_files"}, cfg.Logging.MaxLogFiles)

	setYAMLBool(doc, []string{"exclude", "gitignore"}, cfg.Exclude.GitIgnore)
	setYAMLStringList(doc, []string{"exclude", "paths"}, cfg.Exclude.Paths)

	promoteLineComments(doc)
}

func formatTopLevelModuleSpacing(content string) string {
	// banner 是配置模板中分隔顶层模块的固定横线。
	const banner = "########################################################################"
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return content
	}
	formatted := make([]string, 0, len(lines)+8)
	for i, line := range lines {
		if line == banner && i > 0 && nextLineIsModuleTitle(lines, i) && lastFormattedLine(formatted) != "" {
			formatted = append(formatted, "")
		}
		formatted = append(formatted, line)
	}
	return strings.Join(formatted, "\n")
}

func nextLineIsModuleTitle(lines []string, index int) bool {
	return index+1 < len(lines) && strings.HasPrefix(lines[index+1], "# ")
}

func lastFormattedLine(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}

func configDocument(root *yaml.Node) *yaml.Node {
	if root.Kind == yaml.DocumentNode {
		if len(root.Content) == 0 {
			root.Content = []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}
		}
		return root.Content[0]
	}
	if root.Kind == yaml.MappingNode {
		return root
	}
	return nil
}

func setYAMLString(root *yaml.Node, path []string, value string) {
	node := ensureYAMLPath(root, path)
	setScalarNode(node, "!!str", value, yaml.DoubleQuotedStyle)
}

func setYAMLBool(root *yaml.Node, path []string, value bool) {
	node := ensureYAMLPath(root, path)
	setScalarNode(node, "!!bool", strconv.FormatBool(value), 0)
}

func setYAMLInt(root *yaml.Node, path []string, value int) {
	node := ensureYAMLPath(root, path)
	setScalarNode(node, "!!int", strconv.Itoa(value), 0)
}

func setYAMLStringList(root *yaml.Node, path []string, values []string) {
	node := ensureYAMLPath(root, path)
	comments := yamlCommentsFrom(node)
	itemComments := sequenceScalarComments(node)
	moveCollectionLineCommentToKey(root, path, &comments)
	node.Kind = yaml.SequenceNode
	node.Tag = "!!seq"
	node.Value = ""
	node.Style = 0
	node.Content = nil
	if len(values) == 0 {
		node.Style = yaml.FlowStyle
	}
	applyYAMLComments(node, comments)
	for _, value := range values {
		item := quotedStringNode(value)
		applyYAMLComments(item, itemComments[value])
		node.Content = append(node.Content, item)
	}
}

func setYAMLWorkspaceConfig(root *yaml.Node, workspace WorkspaceConfig) {
	setYAMLInt(root, []string{"workspace", "parallelism"}, workspace.Parallelism)
	setYAMLProjects(root, []string{"workspace", "projects"}, workspace.Projects)
	setOptionalYAMLSequence(root, []string{"workspace"}, "shared", len(workspace.Shared) > 0, workspace.Shared)
	setOptionalYAMLSequence(root, []string{"workspace"}, "contracts", len(workspace.Contracts) > 0, workspace.Contracts)
	setOptionalYAMLSequence(root, []string{"workspace"}, "infra", len(workspace.Infra) > 0, workspace.Infra)
	setOptionalYAMLSequence(root, []string{"workspace"}, "dependencies", len(workspace.Dependencies) > 0, workspace.Dependencies)
}

func setOptionalYAMLSequence(root *yaml.Node, parentPath []string, key string, nonEmpty bool, value any) {
	if !nonEmpty {
		removeYAMLMappingKeys(root, parentPath, key)
		return
	}
	var encoded yaml.Node
	if err := encoded.Encode(value); err != nil {
		return
	}
	target := ensureYAMLPath(root, append(append([]string(nil), parentPath...), key))
	*target = encoded
}

func setYAMLProjects(root *yaml.Node, path []string, projects []WorkspaceProjectConfig) {
	node := ensureYAMLPath(root, path)
	comments := yamlCommentsFrom(node)
	moveCollectionLineCommentToKey(root, path, &comments)
	node.Kind = yaml.SequenceNode
	node.Tag = "!!seq"
	node.Value = ""
	node.Style = 0
	node.Content = nil
	if len(projects) == 0 {
		node.Style = yaml.FlowStyle
	}
	applyYAMLComments(node, comments)
	for _, project := range projects {
		item := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		item.Content = append(item.Content,
			stringKeyNode("id"), quotedStringNode(project.ID),
			stringKeyNode("path"), quotedStringNode(project.Path),
			stringKeyNode("type"), quotedStringNode(project.Type),
			stringKeyNode("language"), quotedStringNode(project.Language),
		)
		node.Content = append(node.Content, item)
	}
}

func ensureYAMLPath(root *yaml.Node, path []string) *yaml.Node {
	current := root
	for i, key := range path {
		last := i == len(path)-1
		next := mappingValue(current, key)
		if next == nil {
			if last {
				next = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str"}
			} else {
				next = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			}
			appendMappingValue(current, key, next)
		}
		if !last && next.Kind != yaml.MappingNode {
			comments := yamlCommentsFrom(next)
			next.Kind = yaml.MappingNode
			next.Tag = "!!map"
			next.Value = ""
			next.Style = 0
			next.Content = nil
			applyYAMLComments(next, comments)
		}
		current = next
	}
	return current
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func mappingKey(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i]
		}
	}
	return nil
}

func mappingKeyForPath(root *yaml.Node, path []string) *yaml.Node {
	if len(path) == 0 {
		return nil
	}
	current := root
	for _, key := range path[:len(path)-1] {
		current = mappingValue(current, key)
		if current == nil {
			return nil
		}
	}
	return mappingKey(current, path[len(path)-1])
}

func removeYAMLMappingKeys(root *yaml.Node, path []string, keys ...string) {
	node := root
	for _, key := range path {
		node = mappingValue(node, key)
		if node == nil {
			return
		}
	}
	if node.Kind != yaml.MappingNode {
		return
	}
	remove := make(map[string]bool, len(keys))
	for _, key := range keys {
		remove[key] = true
	}
	content := node.Content[:0]
	for i := 0; i+1 < len(node.Content); i += 2 {
		if remove[node.Content[i].Value] {
			continue
		}
		content = append(content, node.Content[i], node.Content[i+1])
	}
	node.Content = content
}

func appendMappingValue(node *yaml.Node, key string, value *yaml.Node) {
	if node.Kind != yaml.MappingNode {
		node.Kind = yaml.MappingNode
		node.Tag = "!!map"
		node.Value = ""
		node.Style = 0
		node.Content = nil
	}
	node.Content = append(node.Content, stringKeyNode(key), value)
}

func setScalarNode(node *yaml.Node, tag, value string, style yaml.Style) {
	comments := yamlCommentsFrom(node)
	node.Kind = yaml.ScalarNode
	node.Tag = tag
	node.Value = value
	node.Style = style
	node.Content = nil
	applyYAMLComments(node, comments)
}

func stringKeyNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func quotedStringNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value, Style: yaml.DoubleQuotedStyle}
}

type yamlComments struct {
	Head string
	Line string
	Foot string
}

func yamlCommentsFrom(node *yaml.Node) yamlComments {
	if node == nil {
		return yamlComments{}
	}
	return yamlComments{
		Head: node.HeadComment,
		Line: node.LineComment,
		Foot: node.FootComment,
	}
}

func applyYAMLComments(node *yaml.Node, comments yamlComments) {
	node.HeadComment = comments.Head
	node.LineComment = comments.Line
	node.FootComment = comments.Foot
}

func moveCollectionLineCommentToKey(root *yaml.Node, path []string, comments *yamlComments) {
	if comments == nil || comments.Line == "" {
		return
	}
	key := mappingKeyForPath(root, path)
	if key != nil {
		appendHeadComment(key, comments.Line)
		comments.Line = ""
	}
}

func promoteLineComments(node *yaml.Node) {
	if node == nil {
		return
	}
	switch node.Kind {
	case yaml.DocumentNode:
		for _, child := range node.Content {
			promoteLineComments(child)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			value := node.Content[i+1]
			if key.LineComment != "" {
				appendHeadComment(key, key.LineComment)
				key.LineComment = ""
			}
			if value.LineComment != "" {
				appendHeadComment(key, value.LineComment)
				value.LineComment = ""
			}
			promoteLineComments(value)
		}
	case yaml.SequenceNode:
		for _, item := range node.Content {
			if item.LineComment != "" {
				appendHeadComment(item, item.LineComment)
				item.LineComment = ""
			}
			promoteLineComments(item)
		}
	}
}

func appendHeadComment(node *yaml.Node, comment string) {
	if node == nil {
		return
	}
	for _, line := range strings.Split(comment, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || headCommentContainsLine(node.HeadComment, line) {
			continue
		}
		if node.HeadComment == "" {
			node.HeadComment = line
			continue
		}
		node.HeadComment += "\n" + line
	}
}

func headCommentContainsLine(headComment, line string) bool {
	for _, existing := range strings.Split(headComment, "\n") {
		if strings.TrimSpace(existing) == line {
			return true
		}
	}
	return false
}

func sequenceScalarComments(node *yaml.Node) map[string]yamlComments {
	comments := map[string]yamlComments{}
	if node == nil || node.Kind != yaml.SequenceNode {
		return comments
	}
	for _, item := range node.Content {
		if item.Kind != yaml.ScalarNode || item.Value == "" {
			continue
		}
		itemComments := yamlCommentsFrom(item)
		if itemComments == (yamlComments{}) {
			continue
		}
		comments[item.Value] = itemComments
	}
	return comments
}
