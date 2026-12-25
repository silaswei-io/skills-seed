package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestScanStaticDependenciesGoModRequireAndReplace(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	write("core-engine/go.mod", "module gitlab.example.com/group/core-engine.git\n\ngo 1.26\n")
	write("crypto-sdk/go.mod", "module example.com/security/crtapi\n\ngo 1.26\n")
	write("unused-tool/go.mod", "module example.com/tools/unused\n\ngo 1.26\n")

	// ca_admin 直接 require core-engine（不带 .git 后缀亦可唯一匹配），但 unused-tool 为 // indirect 不应计入直接依赖。
	write("ca_admin/go.mod", `module ca_admin

go 1.26

require (
	gitlab.example.com/group/core-engine v1.2.0
	example.com/tools/unused v0.1.0 // indirect
)
`)
	// ra_admin 同时依赖 core-engine.git，并通过本地路径 replace 指向 crypto-sdk（同时含被注释掉的无效 replace）。
	write("ra_admin/backend/go.mod", `module ra_admin

go 1.26

require (
	gitlab.example.com/group/core-engine.git v1.2.0
)

// replace example.com/tools/unused => ../../unused-tool
replace example.com/legacy/sdk => ../../crypto-sdk
`)

	projects := []domain.WorkspaceProject{
		{ID: "ca_admin", Path: "ca_admin", Type: "backend", Language: "go"},
		{ID: "ra_admin", Path: "ra_admin", Type: "backend", Language: "go"},
		{ID: "core-engine", Path: "core-engine", Type: "library", Language: "go"},
		{ID: "crypto-sdk", Path: "crypto-sdk", Type: "library", Language: "go"},
		{ID: "unused-tool", Path: "unused-tool", Type: "library", Language: "go"},
	}

	deps, shared := ScanStaticDependencies(root, projects, "zh-CN")
	require.Equal(t, []domain.WorkspaceDependency{
		{
			FromProjectID: "ca_admin",
			To:            domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "core-engine"},
			Reason:        "go.mod require gitlab.example.com/group/core-engine",
		},
		{
			FromProjectID: "ra_admin",
			To:            domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "core-engine"},
			Reason:        "go.mod require gitlab.example.com/group/core-engine.git",
		},
		{
			FromProjectID: "ra_admin",
			To:            domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "crypto-sdk"},
			Reason:        "go.mod replace example.com/legacy/sdk => ../../crypto-sdk",
		},
	}, deps)

	// core-engine 被 ca_admin 与 ra_admin 两个子项目共同依赖，应自动标记为 Shared；crypto-sdk 仅单方依赖不标记 Shared。
	require.Len(t, shared, 1)
	require.Equal(t, "core-engine", shared[0].Path)
	require.Equal(t, []string{"core-engine"}, shared[0].Producers)
	require.Equal(t, []string{"ca_admin", "ra_admin"}, shared[0].Consumers)
	require.Equal(t, []string{"core-engine", "ca_admin", "ra_admin"}, shared[0].AffectedProjects)
}

func TestScanStaticDependenciesPackageJSONCargoAndPom(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	// 1. Node/TS package.json
	write("ui-kit/package.json", `{"name": "@acme/ui-kit", "version": "1.0.0"}`)
	write("design-tokens/package.json", `{"name": "@acme/tokens", "version": "1.0.0"}`)
	write("admin-web/package.json", `{
  "name": "admin-web",
  "dependencies": {
    "@acme/ui-kit": "workspace:*"
  },
  "devDependencies": {
    "local-tokens": "file:../design-tokens"
  }
}`)
	write("portal-web/package.json", `{
  "name": "portal-web",
  "peerDependencies": {
    "@acme/ui-kit": "^1.0.0"
  }
}`)

	// 2. Rust Cargo.toml
	write("rust-core/Cargo.toml", "[package]\nname = \"acme_core\"\nversion = \"0.1.0\"\n")
	write("rust-worker/Cargo.toml", "[package]\nname = \"acme_worker\"\nversion = \"0.1.0\"\n\n[dependencies]\ncore_alias = { path = \"../rust-core\", package = \"acme_core\" }\n")

	// 3. Java Maven pom.xml
	write("java-common/pom.xml", `<project>
  <parent><groupId>com.acme.platform</groupId><artifactId>parent</artifactId></parent>
  <artifactId>common-domain</artifactId>
</project>`)
	write("java-api/pom.xml", `<project>
  <groupId>com.acme.platform</groupId>
  <artifactId>platform-api</artifactId>
  <dependencies>
    <dependency>
      <groupId>${project.groupId}</groupId>
      <artifactId>common-domain</artifactId>
    </dependency>
  </dependencies>
</project>`)

	projects := []domain.WorkspaceProject{
		{ID: "ui-kit", Path: "ui-kit", Type: "library", Language: "typescript"},
		{ID: "design-tokens", Path: "design-tokens", Type: "library", Language: "typescript"},
		{ID: "admin-web", Path: "admin-web", Type: "frontend", Language: "typescript"},
		{ID: "portal-web", Path: "portal-web", Type: "frontend", Language: "typescript"},
		{ID: "rust-core", Path: "rust-core", Type: "library", Language: "rust"},
		{ID: "rust-worker", Path: "rust-worker", Type: "service", Language: "rust"},
		{ID: "java-common", Path: "java-common", Type: "library", Language: "java"},
		{ID: "java-api", Path: "java-api", Type: "backend", Language: "java"},
	}

	deps, shared := ScanStaticDependencies(root, projects, "en-US")
	depSet := make(map[string]string, len(deps))
	for _, d := range deps {
		depSet[d.FromProjectID+"->"+d.To.Value] = d.Reason
	}

	require.Contains(t, depSet["admin-web->ui-kit"], "package.json dependencies @acme/ui-kit")
	require.Contains(t, depSet["admin-web->design-tokens"], "file:../design-tokens")
	require.Contains(t, depSet["portal-web->ui-kit"], "package.json peerDependencies @acme/ui-kit")
	require.Contains(t, depSet["rust-worker->rust-core"], "Cargo.toml core_alias (path ../rust-core)")
	require.Contains(t, depSet["java-api->java-common"], "pom.xml com.acme.platform:common-domain")

	require.Len(t, shared, 1)
	require.Equal(t, "ui-kit", shared[0].Path)
	require.Equal(t, []string{"admin-web", "portal-web"}, shared[0].Consumers)
}

func TestEnrichAndReconcilePreserveManualWorkspaceDependenciesAndShared(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	root := t.TempDir()
	for _, dir := range []string{"api", "worker", "core", "proto"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, dir), 0o755))
	}
	require.NoError(t, os.WriteFile(filepath.Join(root, "core", "go.mod"), []byte("module example.com/core\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "api", "go.mod"), []byte("module example.com/api\nrequire example.com/core v0.1.0\n"), 0o644))

	wsCfg := config.WorkspaceConfig{
		Projects: []config.WorkspaceProjectConfig{
			{ID: "api", Path: "api", Type: "backend", Language: "go"},
			{ID: "worker", Path: "worker", Type: "backend", Language: "go"},
			{ID: "core", Path: "core", Type: "library", Language: "go"},
		},
		Shared: []domain.WorkspacePath{
			{Path: "proto", Description: "手工配置的共享 proto 目录", Consumers: []string{"api", "worker"}},
		},
		Dependencies: []domain.WorkspaceDependency{
			{
				FromProjectID: "api",
				To:            domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "core"},
				Reason:        "手工优先保留的自定义依赖原因",
			},
			{
				FromProjectID: "worker",
				To:            domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "core"},
				Reason:        "手工声明的运行时 RPC/库依赖",
			},
		},
	}

	profile := ProfileFromConfig("demo-ws", root, wsCfg)
	EnrichProfileWithStaticDependencies(profile, "zh-CN")

	require.Len(t, profile.Dependencies, 2)
	require.Equal(t, "手工优先保留的自定义依赖原因", profile.Dependencies[0].Reason)
	require.Equal(t, "手工声明的运行时 RPC/库依赖", profile.Dependencies[1].Reason)

	// proto（手工配置）与 core（手工+静态合起来满足 2 个消费者）均保留在 Shared 中。
	sharedByPath := make(map[string]domain.WorkspacePath, len(profile.Shared))
	for _, item := range profile.Shared {
		sharedByPath[item.Path] = item
	}
	require.Contains(t, sharedByPath, "proto")
	require.Equal(t, "手工配置的共享 proto 目录", sharedByPath["proto"].Description)
	require.Contains(t, sharedByPath, "core")
	require.Equal(t, []string{"api", "worker"}, sharedByPath["core"].Consumers)
}
