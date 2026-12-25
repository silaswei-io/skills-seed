package sourcecode

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestVerifierKeepsOnlySourceBackedUtilities(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "helper.go"), []byte(`package helper

func BuildResponse(value any) error { return nil }
`), 0o644))
	verifier := newTestVerifier(t, root)

	utilities := verifier.VerifyUtilities([]domain.UtilityFunction{
		{Name: "BuildResponse", File: "helper.go:99", Signature: "func BuildResponse(value any) error", Description: "unverified description"},
		{Name: "SuccessResp", File: "helper.go:3", Signature: "func SuccessResp()"},
	})

	require.Len(t, utilities, 1)
	require.Equal(t, "BuildResponse", utilities[0].Name)
	require.Equal(t, "helper.go:3", utilities[0].File)
	require.Empty(t, utilities[0].Description)
}

func TestVerifierKeepsOnlyVerifiedMethodFacts(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "component.go"), []byte(`package component

func Check(uuid string) error { return nil }
`), 0o644))
	verifier := newTestVerifier(t, root)

	methods := verifier.VerifyBusinessMethods([]domain.BusinessMethod{
		{
			Name:          "component.Check",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "component.go:99"},
			Function:      "func Check(uuid string) error",
			Description:   "unverified behavior",
			Usage:         "unverified usage",
			Prerequisites: "unverified prerequisite",
			Returns:       "unverified result",
			Type:          "domain",
		},
		{
			Name:         "component.Missing",
			CodeLocation: domain.CodeLocation{CurrentLocation: "component.go:3"},
			Function:     "func Missing() error",
		},
	})

	require.Len(t, methods, 1)
	require.Equal(t, "Check", methods[0].Name)
	require.Equal(t, "component.go:3", methods[0].DisplayLocation())
	require.Equal(t, domain.CodeLocationStatusValid, methods[0].CodeLocation.Status)
	require.Equal(t, "func Check(uuid string) error", methods[0].Function)
	require.Equal(t, "unverified behavior", methods[0].Description)
	require.Equal(t, "unverified usage", methods[0].Usage)
	require.Equal(t, "unverified prerequisite", methods[0].Prerequisites)
	require.Equal(t, "unverified result", methods[0].Returns)
	require.Equal(t, "domain", methods[0].Type)
}

func TestVerifierReplacesCandidateSignatureWithSourceSignature(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "service.go"), []byte(`package service

type Service struct{}

func (s *Service) Publish(ctx string) (bool, error) { return true, nil }
`), 0o644))
	verifier := newTestVerifier(t, root)

	methods := verifier.VerifyBusinessMethods([]domain.BusinessMethod{
		{
			Name:         "(*service.Service).Publish",
			Function:     "Publish(ctx int) (bool, error)",
			CodeLocation: domain.CodeLocation{CurrentLocation: "service.go:5"},
		},
	})

	require.Len(t, methods, 1)
	require.Equal(t, "Publish", methods[0].Name)
	require.Equal(t, "func (s *Service) Publish(ctx string) (bool, error)", methods[0].Function)
	require.Equal(t, methods[0].Function, methods[0].CodeLocation.Snapshot.Signature)
}

func TestVerifierKeepsOnlyASTBackedEvidenceLocations(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "service.go"), []byte(`package service

func Publish() {}
`), 0o644))
	verifier := newTestVerifier(t, root)

	locations := verifier.VerifyEvidenceLocations([]domain.PatternEvidenceLocation{
		{Path: "service.go", Line: 99, Symbol: "Publish", Kind: "function", Description: "unverified semantics"},
		{Path: "service.go", Line: 3, Symbol: "Missing", Kind: "function"},
	})

	require.Len(t, locations, 1)
	require.Equal(t, domain.PatternEvidenceLocation{
		Path:       "service.go",
		Line:       3,
		Symbol:     "Publish",
		Kind:       "function",
		Confidence: 1,
	}, locations[0])
}

func TestVerifierEnforcesGoExportedGateAndExcludesProcessEntrypoints(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "repo.go"), []byte(`package repo

type privateStore struct{}

func (s *privateStore) UpdateCAS(id int64) (bool, error) { return true, nil }

func internalHelper(raw string) string { return raw }

type PublicStore struct{}

func (s *PublicStore) SaveOrder(id string) error { return nil }
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte(`package main

func main() {}
func bootHelper() {}
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "OrderCard.vue"), []byte(`<template><div>{{ title }}</div></template>
<script setup lang="ts">
const title = 'Order'
</script>
`), 0o644))
	verifier := newTestVerifier(t, root)

	methods := verifier.VerifyBusinessMethods([]domain.BusinessMethod{
		{
			Name:         "UpdateCAS",
			CodeLocation: domain.CodeLocation{CurrentLocation: "repo.go:5"},
			Function:     "placeholder",
		},
		{
			Name:         "internalHelper",
			CodeLocation: domain.CodeLocation{CurrentLocation: "repo.go:7"},
			Function:     "placeholder",
		},
		{
			Name:         "bootHelper",
			CodeLocation: domain.CodeLocation{CurrentLocation: "main.go:4"},
			Function:     "placeholder",
		},
		{
			Name:         "SaveOrder",
			CodeLocation: domain.CodeLocation{CurrentLocation: "repo.go:11"},
			Function:     "placeholder",
		},
		{
			Name:         "main",
			CodeLocation: domain.CodeLocation{CurrentLocation: "main.go:3"},
			Function:     "placeholder",
		},
		{
			Name:         "OrderCard",
			CodeLocation: domain.CodeLocation{CurrentLocation: "OrderCard.vue:1"},
			Function:     "placeholder",
		},
	})

	require.Len(t, methods, 2)
	require.Equal(t, "SaveOrder", methods[0].Name)
	require.Equal(t, "OrderCard", methods[1].Name)
	require.Equal(t, "component OrderCard", methods[1].Function)
}

func TestVerifierPreservesJavaCSharpTSBusinessMainMethodsWithRealCodeGraphScan(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "OrderDomain.java"), []byte(`public class OrderDomain {
  public String main(String orderId) {
    return orderId;
  }
}
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "App.java"), []byte(`public class App {
  public static void main(String[] args) {}
}
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "BillingService.cs"), []byte(`public class BillingService {
  public string Main(string invoiceId) {
    return invoiceId;
  }
}
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "Program.cs"), []byte(`public class Program {
  public static void Main(string[] args) {}
}
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "flow.ts"), []byte(`export function main(req: string): string {
  return req;
}
`), 0o644))

	verifier := newTestVerifier(t, root)
	methods := verifier.VerifyBusinessMethods([]domain.BusinessMethod{
		{Name: "main", CodeLocation: domain.CodeLocation{CurrentLocation: "OrderDomain.java:2"}, Function: "placeholder"},
		{Name: "main", CodeLocation: domain.CodeLocation{CurrentLocation: "App.java:2"}, Function: "placeholder"},
		{Name: "Main", CodeLocation: domain.CodeLocation{CurrentLocation: "BillingService.cs:2"}, Function: "placeholder"},
		{Name: "Main", CodeLocation: domain.CodeLocation{CurrentLocation: "Program.cs:2"}, Function: "placeholder"},
		{Name: "main", CodeLocation: domain.CodeLocation{CurrentLocation: "flow.ts:1"}, Function: "placeholder"},
	})

	require.Len(t, methods, 3)
	require.Equal(t, "OrderDomain.java:2", methods[0].DisplayLocation())
	require.Equal(t, "BillingService.cs:2", methods[1].DisplayLocation())
	require.Equal(t, "flow.ts:1", methods[2].DisplayLocation())
}

func newTestVerifier(t *testing.T, root string) *Verifier {
	t.Helper()
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	refs := make([]Reference, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		refs = append(refs, Reference{Path: entry.Name(), Name: "probe"})
	}
	catalog, err := NewResolver("embedded").Resolve(context.Background(), root, refs)
	require.NoError(t, err)
	return NewVerifier(catalog)
}
