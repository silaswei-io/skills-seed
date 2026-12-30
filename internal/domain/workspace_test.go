package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestWorkspaceDependencyAndReferenceYAMLRoundTrip(t *testing.T) {
	input := `
from_project_id: web-app
to:
  kind: project
  value: api-service
reason: consumes REST API
`
	var dep WorkspaceDependency
	require.NoError(t, yaml.Unmarshal([]byte(input), &dep))
	require.Equal(t, "web-app", dep.FromProjectID)
	require.Equal(t, WorkspaceReferenceProject, dep.To.Kind)
	require.Equal(t, "api-service", dep.To.Value)
	require.Equal(t, "consumes REST API", dep.Reason)

	out, err := yaml.Marshal(&dep)
	require.NoError(t, err)
	text := string(out)
	require.Contains(t, text, "from_project_id: web-app")
	require.Contains(t, text, "kind: project")
	require.Contains(t, text, "value: api-service")
	require.Contains(t, text, "reason: consumes REST API")
	require.NotContains(t, text, "fromprojectid")

	// Empty reason is omitted via omitempty.
	depNoReason := WorkspaceDependency{
		FromProjectID: "cli",
		To:            WorkspaceReference{Kind: WorkspaceReferencePath, Value: "shared/proto"},
	}
	outNoReason, err := yaml.Marshal(&depNoReason)
	require.NoError(t, err)
	require.NotContains(t, string(outNoReason), "reason:")
}
