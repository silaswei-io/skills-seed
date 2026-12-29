package aicontract

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestJSONSchemaGeneratesDTOContract(t *testing.T) {
	schema, err := JSONSchema(ContractAnalyzeCurrentCodebaseBatch)

	require.NoError(t, err)
	require.Contains(t, schema, `"focuses"`)
	require.Contains(t, schema, `"business_method"`)
	require.Contains(t, schema, "canonical reusable capability entry")
	require.Contains(t, schema, "complete signature")
	require.Contains(t, schema, `"current_location"`)
	require.NotContains(t, schema, `"profile_delta"`)
	require.NotContains(t, schema, `"validation_commands"`)
	require.Contains(t, schema, `src/component/file.ext:140`)
	require.Contains(t, schema, `never output code_location as a single string`)
	require.Contains(t, schema, `"additionalProperties": false`)

	var contract map[string]any
	require.NoError(t, json.Unmarshal([]byte(schema), &contract))
	currentLocation, ok := findSchemaProperty(contract, "current_location")
	require.True(t, ok)
	require.Equal(t, "string", currentLocation["type"])
	require.Contains(t, currentLocation["description"], "repository-relative source file and 1-based line")
	require.Contains(t, currentLocation["examples"], "src/component/file.ext:140")
}

func TestStructuredOutputSchemaOmitsUnsupportedMetaSchema(t *testing.T) {
	for name := range outputTypes {
		schema, err := StructuredOutputSchema(name)

		require.NoError(t, err, name)
		require.NotContains(t, schema, `"$schema"`, name)
		require.Contains(t, schema, `"additionalProperties": false`, name)
		var contract map[string]any
		require.NoError(t, json.Unmarshal([]byte(schema), &contract), name)
	}
}

func TestStrictStructuredOutputSchemaRequiresEveryObjectProperty(t *testing.T) {
	for name := range outputTypes {
		data, err := StrictStructuredOutputSchema(name)

		require.NoError(t, err, name)
		var schema map[string]any
		require.NoError(t, json.Unmarshal([]byte(data), &schema), name)
		requireStrictRequiredProperties(t, schema, name)
	}
}

func TestStrictStructuredOutputSchemaAllowsNullForOptionalEnums(t *testing.T) {
	delta := decodeStrictSchema(t, ContractAnalyzeCurrentDeltaBatch)
	assessment, container, ok := findSchemaPropertyWithContainer(delta, "assessment")
	require.True(t, ok)
	require.Contains(t, schemaStringList(container["required"]), "assessment")
	require.ElementsMatch(t, []string{"string", "null"}, schemaStringList(assessment["type"]))
	require.Contains(t, assessment["enum"].([]any), nil)
}

func TestStructuredOutputSchemaAllowsExplicitNullForOptionalFields(t *testing.T) {
	data, err := StructuredOutputSchema(ContractAnalyzeCurrentDeltaBatch)
	require.NoError(t, err)

	var schema map[string]any
	require.NoError(t, json.Unmarshal([]byte(data), &schema))
	changes := schema["properties"].(map[string]any)["knowledge_changes"].(map[string]any)
	items := changes["items"].(map[string]any)
	proposal := items["properties"].(map[string]any)["proposal"].(map[string]any)
	require.ElementsMatch(t, []any{"object", "null"}, proposal["type"])
}

func TestStructuredOutputSchemaEncodesDTOValueConstraints(t *testing.T) {
	batch := decodeSchema(t, ContractAnalyzeCurrentCodebaseBatch)
	requireRequiredFields(t, batch, "focuses")
	requireRequiredFields(t, mustFindSchemaContainer(t, batch, "focus_id"), "focus_id", "focus_name", "patterns", "profile_refresh_recommended")
	requireRequiredFields(t, mustFindSchemaContainer(t, batch, "category"), "id", "name", "category", "description", "good_example", "bad_example", "rule", "confidence", "frequency", "knowledge_flags")
	flags, _, ok := findSchemaPropertyWithContainer(batch, "knowledge_flags")
	require.True(t, ok)
	require.Equal(t, "array", flags["type"])
	require.ElementsMatch(t, []string{"operational_risk"}, schemaStringList(flags["items"].(map[string]any)["enum"]))

	currentLocation, container, ok := findSchemaPropertyWithContainer(batch, "current_location")
	require.True(t, ok)
	require.Equal(t, "string", currentLocation["type"])
	require.Contains(t, schemaStringList(container["required"]), "current_location")

	learning := decodeSchema(t, ContractAnalyzeCurrentCodebaseBatch)
	category, _, ok := findSchemaPropertyWithContainer(learning, "category")
	require.True(t, ok)
	require.ElementsMatch(t, []string{
		"naming", "error", "structure", "concurrency", "business",
		"api", "database", "utils", "middleware", "config",
	}, schemaStringList(category["enum"]))
	confidence, _, ok := findSchemaPropertyWithContainer(learning, "confidence")
	require.True(t, ok)
	require.Equal(t, float64(0), confidence["minimum"])
	require.Equal(t, float64(1), confidence["maximum"])

	delta := decodeSchema(t, ContractAnalyzeCurrentDeltaBatch)
	requireRequiredFields(t, delta, "knowledge_changes", "profile_refresh_recommended")
	requireRequiredFields(t, mustFindSchemaContainer(t, delta, "focus_action"), "focus_action", "focus_id", "pattern_action", "anchors", "reason")
	requireRequiredFields(t, mustFindSchemaContainer(t, delta, "change_kind"), "path", "change_kind", "description")

	changeKind, _, ok := findSchemaPropertyWithContainer(delta, "change_kind")
	require.True(t, ok)
	require.ElementsMatch(t, []string{"present", "deleted"}, schemaStringList(changeKind["enum"]))
	line, _, ok := findSchemaPropertyWithContainer(delta, "line")
	require.True(t, ok)
	require.Equal(t, float64(1), line["minimum"])

	normalize := decodeSchema(t, ContractNormalizePatterns)
	requireRequiredFields(t, normalize, "patterns", "dropped")
	requireRequiredFields(t, mustFindSchemaContainer(t, normalize, "source_ids"), "id", "name", "category", "description", "rule", "confidence", "source_ids")
	requireRequiredFields(t, mustFindSchemaContainer(t, normalize, "reason_code"), "id", "reason_code", "reason")
	sourceIDs, _, ok := findSchemaPropertyWithContainer(normalize, "source_ids")
	require.True(t, ok)
	require.Equal(t, "array", sourceIDs["type"])
	reasonCode, _, ok := findSchemaPropertyWithContainer(normalize, "reason_code")
	require.True(t, ok)
	require.Contains(t, schemaStringList(reasonCode["enum"]), "overfiltered_source_backed")
}

func TestDeltaSchemaConstrainsFocusIDsOneToOne(t *testing.T) {
	data, err := StructuredOutputSchemaWithOptions(ContractAnalyzeCurrentDeltaBatch, StructuredOutputOptions{
		FocusIDs: []string{"frontend-routing", "auth", "auth"},
	})
	require.NoError(t, err)

	var schema map[string]any
	require.NoError(t, json.Unmarshal([]byte(data), &schema))
	changes := schema["properties"].(map[string]any)["knowledge_changes"].(map[string]any)
	require.Equal(t, float64(2), changes["minItems"])
	require.Equal(t, float64(2), changes["maxItems"])
	require.Equal(t, true, changes["uniqueItems"])
	focusID, _, ok := findSchemaPropertyWithContainer(schema, "focus_id")
	require.True(t, ok)
	require.ElementsMatch(t, []string{"auth", "frontend-routing"}, schemaStringList(focusID["enum"]))
}

func TestCodebaseBatchSchemaConstrainsFocusIDsOneToOne(t *testing.T) {
	data, err := StructuredOutputSchemaWithOptions(ContractAnalyzeCurrentCodebaseBatch, StructuredOutputOptions{
		FocusIDs: []string{"frontend-routing", "auth", "auth"},
	})
	require.NoError(t, err)

	var schema map[string]any
	require.NoError(t, json.Unmarshal([]byte(data), &schema))
	focuses := schema["properties"].(map[string]any)["focuses"].(map[string]any)
	require.Equal(t, float64(2), focuses["minItems"])
	require.Equal(t, float64(2), focuses["maxItems"])
	require.Equal(t, true, focuses["uniqueItems"])
	focusID, _, ok := findSchemaPropertyWithContainer(schema, "focus_id")
	require.True(t, ok)
	require.ElementsMatch(t, []string{"auth", "frontend-routing"}, schemaStringList(focusID["enum"]))
}

func TestResourceOptimizationSchemasRequireContentAndAllowRoutingMetadata(t *testing.T) {
	for _, contract := range []string{ContractOptimizeWorkflow, ContractOptimizeRule} {
		schema := decodeSchema(t, contract)
		properties := schema["properties"].(map[string]any)
		require.Len(t, properties, 3)
		require.Contains(t, properties, "content")
		require.Contains(t, properties, "summary")
		require.Contains(t, properties, "route_terms")
		require.Equal(t, []string{"content"}, schemaStringList(schema["required"]))
	}
}

func TestJSONSchemaRejectsUnknownContract(t *testing.T) {
	schema, err := JSONSchema("MissingOutput")

	require.Error(t, err)
	require.Empty(t, schema)

	schema, err = StructuredOutputSchema("MissingOutput")
	require.Error(t, err)
	require.Empty(t, schema)
}

func findSchemaProperty(schema map[string]any, name string) (map[string]any, bool) {
	property, _, ok := findSchemaPropertyWithContainer(schema, name)
	return property, ok
}

func mustFindSchemaContainer(t *testing.T, schema map[string]any, name string) map[string]any {
	t.Helper()
	_, container, ok := findSchemaPropertyWithContainer(schema, name)
	require.True(t, ok, "schema property %q not found", name)
	return container
}

func requireRequiredFields(t *testing.T, schema map[string]any, names ...string) {
	t.Helper()
	required := schemaStringList(schema["required"])
	for _, name := range names {
		require.Contains(t, required, name)
	}
}

func findSchemaPropertyWithContainer(schema map[string]any, name string) (map[string]any, map[string]any, bool) {
	if properties, ok := schema["properties"].(map[string]any); ok {
		if property, ok := properties[name].(map[string]any); ok {
			return property, schema, true
		}
		for _, property := range properties {
			if nested, ok := property.(map[string]any); ok {
				if found, container, ok := findSchemaPropertyWithContainer(nested, name); ok {
					return found, container, true
				}
			}
		}
	}
	if items, ok := schema["items"].(map[string]any); ok {
		return findSchemaPropertyWithContainer(items, name)
	}
	return nil, nil, false
}

func decodeSchema(t *testing.T, name string) map[string]any {
	t.Helper()
	data, err := StructuredOutputSchema(name)
	require.NoError(t, err)
	var schema map[string]any
	require.NoError(t, json.Unmarshal([]byte(data), &schema))
	return schema
}

func decodeStrictSchema(t *testing.T, name string) map[string]any {
	t.Helper()
	data, err := StrictStructuredOutputSchema(name)
	require.NoError(t, err)
	var schema map[string]any
	require.NoError(t, json.Unmarshal([]byte(data), &schema))
	return schema
}

func requireStrictRequiredProperties(t *testing.T, schema map[string]any, name string) {
	t.Helper()
	properties, _ := schema["properties"].(map[string]any)
	if len(properties) > 0 {
		names := make([]string, 0, len(properties))
		for propertyName := range properties {
			names = append(names, propertyName)
		}
		require.ElementsMatch(t, names, schemaStringList(schema["required"]), name)
		for _, property := range properties {
			propertySchema, ok := property.(map[string]any)
			require.True(t, ok, name)
			requireStrictRequiredProperties(t, propertySchema, name)
		}
	}
	if items, ok := schema["items"].(map[string]any); ok {
		requireStrictRequiredProperties(t, items, name)
	}
	for _, keyword := range []string{"allOf", "anyOf", "oneOf"} {
		variants, _ := schema[keyword].([]any)
		for _, variant := range variants {
			if variantSchema, ok := variant.(map[string]any); ok {
				requireStrictRequiredProperties(t, variantSchema, name)
			}
		}
	}
}

func schemaStringList(value any) []string {
	items, _ := value.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}
