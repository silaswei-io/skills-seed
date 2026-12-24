package parser

import (
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/stretchr/testify/require"
)

func TestValidateContractResultRejectsUnknownContract(t *testing.T) {
	require.ErrorContains(t, ValidateContractResult("missing", aicontract.StructuredOutputOptions{}, `{}`), "unknown AI output contract")
}

func TestValidateContractResultSupportsEveryOutputContract(t *testing.T) {
	tests := []struct {
		contract string
		output   string
	}{
		{aicontract.ContractProjectProfile, `{}`},
		{aicontract.ContractAuthorityExtraction, `{}`},
		{aicontract.ContractAnalyzeCurrentCodebaseBatch, `{"focuses":[]}`},
		{aicontract.ContractAnalyzeCurrentDeltaBatch, `{"knowledge_changes":[],"profile_refresh_recommended":{"needed":false}}`},
		{aicontract.ContractNormalizePatterns, `{}`},
		{aicontract.ContractWorkspaceProfile, `{}`},
		{aicontract.ContractWorkspaceSpec, `{}`},
		{aicontract.ContractOptimizeWorkflow, `{}`},
		{aicontract.ContractOptimizeRule, `{}`},
	}
	for _, test := range tests {
		t.Run(test.contract, func(t *testing.T) {
			require.NoError(t, ValidateContractResult(test.contract, aicontract.StructuredOutputOptions{}, test.output))
		})
	}
}

func TestContractValidatorAppliesSchemaBeforeBusinessSemantics(t *testing.T) {
	schema, err := aicontract.StructuredOutputSchema(aicontract.ContractAnalyzeCurrentCodebaseBatch)
	require.NoError(t, err)
	validator, err := CompileContractValidator(aicontract.ContractAnalyzeCurrentCodebaseBatch, schema, aicontract.StructuredOutputOptions{})
	require.NoError(t, err)

	require.ErrorContains(t, validator.Validate(`{"focuses":[{"focus_id":"f1"}]}`), "focus_name")
	require.NoError(t, validator.Validate(`{"focuses":[{"focus_id":"f1","focus_name":"Focus 1","patterns":[],"profile_refresh_recommended":{"needed":false}}]}`))
	require.ErrorContains(t, (*ContractValidator)(nil).Validate(`{}`), "not configured")
}

func TestCompileContractValidatorRejectsInvalidSchema(t *testing.T) {
	_, err := CompileContractValidator(aicontract.ContractAnalyzeCurrentCodebaseBatch, `{"type":7}`, aicontract.StructuredOutputOptions{})
	require.ErrorContains(t, err, "compile structured output schema")
}
