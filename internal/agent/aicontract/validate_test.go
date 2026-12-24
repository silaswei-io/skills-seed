package aicontract

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStructuredOutputValidatorUsesDynamicFocusContract(t *testing.T) {
	schema, err := StructuredOutputSchemaWithOptions(ContractAnalyzeCurrentCodebaseBatch, StructuredOutputOptions{
		FocusIDs: []string{"app-boot-auth-chain"},
	})
	require.NoError(t, err)
	validator, err := CompileStructuredOutputValidator(schema)
	require.NoError(t, err)

	require.NoError(t, validator.Validate(`{
		"focuses": [{
			"focus_id": "app-boot-auth-chain",
			"focus_name": "Auth Chain",
			"patterns": [],
			"profile_refresh_recommended": {"needed": false}
		}]
	}`))

	err = validator.Validate(`{
		"focuses": [{
			"focus_id": "app-boot-auth-chain",
			"patterns": []
		}]
	}`)
	require.ErrorContains(t, err, "focus_name")
}

func TestStructuredOutputValidatorRejectsWrongDynamicID(t *testing.T) {
	schema, err := StructuredOutputSchemaWithOptions(ContractAnalyzeCurrentCodebaseBatch, StructuredOutputOptions{
		FocusIDs: []string{"expected"},
	})
	require.NoError(t, err)
	validator, err := CompileStructuredOutputValidator(schema)
	require.NoError(t, err)

	err = validator.Validate(`{
		"focuses": [{
			"focus_id": "unexpected",
			"focus_name": "Unexpected",
			"patterns": [],
			"profile_refresh_recommended": {"needed": false}
		}]
	}`)

	require.ErrorContains(t, err, "focus_id")
}

func TestStructuredOutputValidatorRejectsInvalidInputs(t *testing.T) {
	_, err := CompileStructuredOutputValidator(`{"type":`)
	require.ErrorContains(t, err, "decode structured output schema")

	validator, err := CompileStructuredOutputValidator(`{"type":"object"}`)
	require.NoError(t, err)
	require.ErrorContains(t, validator.Validate(`{"value":1} {"value":2}`), "multiple JSON values")
	require.ErrorContains(t, validator.Validate(`{"value":1} trailing`), "invalid character")
	require.ErrorContains(t, (*StructuredOutputValidator)(nil).Validate(`{}`), "not configured")
}

func TestCompileStructuredOutputValidatorRejectsInvalidSchemaKeyword(t *testing.T) {
	_, err := CompileStructuredOutputValidator(`{"type":7}`)
	require.ErrorContains(t, err, "compile structured output schema")
}
