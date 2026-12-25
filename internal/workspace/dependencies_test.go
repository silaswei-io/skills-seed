package workspace

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestScanStaticDependenciesRecursiveNestedManifestsAcrossMainstreamEcosystems(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	// 1. Go 嵌套插件清单 + 必须跳过 vendor 与隐藏目录中的清单。
	write("go-core/go.mod", "module example.com/suite/go-core\n\ngo 1.26\n")
	write("go-host/go.mod", "module example.com/suite/go-host\n\ngo 1.26\n")
	write("go-host/plugins/auth/go.mod", "module example.com/suite/go-host/plugins/auth\n\nrequire example.com/suite/go-core v1.0.0\n")
	write("go-host/vendor/fake/go.mod", "module fake\n\nrequire example.com/suite/unused-go v1.0.0\n")
	write("go-host/.hidden/go.mod", "module hidden\n\nrequire example.com/suite/unused-go v1.0.0\n")
	write("go-worker/submodules/runner/go.mod", "module example.com/suite/go-worker/runner\n\nreplace example.com/legacy => ../../../go-core\n")
	write("unused-go/go.mod", "module example.com/suite/unused-go\n\ngo 1.26\n")

	// 2. Node/TS 嵌套包清单 + 必须跳过 node_modules 与 dist。
	write("ui-shared/packages/components/package.json", `{"name":"@suite/components","version":"1.0.0"}`)
	write("web-portal/apps/console/package.json", `{"name":"console","dependencies":{"@suite/components":"workspace:*"}}`)
	write("web-portal/node_modules/ghost/package.json", `{"name":"ghost","dependencies":{"@suite/unused":"1.0.0"}}`)
	write("web-portal/dist/package.json", `{"name":"dist-ghost","dependencies":{"@suite/unused":"1.0.0"}}`)
	write("unused-ui/package.json", `{"name":"@suite/unused","version":"1.0.0"}`)

	// 3. Python 嵌套 pyproject.toml（PEP 621 + Poetry + uv sources，含 PEP 503 名称归一化，跳过 .venv）。
	write("py-sdk/pyproject.toml", "[project]\nname = \"Suite_Core.SDK\"\nversion = \"0.1.0\"\n")
	write("py-utils/pyproject.toml", "[tool.poetry]\nname = \"suite-utils\"\nversion = \"0.1.0\"\n")
	write("py-service/services/ingest/pyproject.toml", `
[project]
name = "ingest-worker"
dependencies = ["suite-core-sdk>=0.1.0; python_version>='3.11'"]

[tool.poetry.dependencies]
python = "^3.11"
suite_utils = { path = "../../../py-utils" }
`)
	write("py-cli/apps/cli/pyproject.toml", `
[project]
name = "suite-cli"
dependencies = ["suite-core-sdk"]

[tool.uv.sources]
suite-core-sdk = { path = "../../../py-sdk" }
`)
	write("py-service/.venv/lib/pyproject.toml", "[project]\nname = \"venv\"\ndependencies = [\"suite-unused\"]\n")

	// 4. JVM 跨构建工具嵌套清单：Maven pom.xml + Gradle build.gradle.kts / settings.gradle.kts。
	write("jvm-common/modules/model/pom.xml", `<project>
  <groupId>com.suite.platform</groupId>
  <artifactId>common-model</artifactId>
</project>`)
	write("gradle-lib/settings.gradle.kts", "rootProject.name = \"gradle-crypto\"\n")
	write("gradle-lib/build.gradle.kts", "group = \"com.suite.platform\"\n")
	write("gradle-app/services/gateway/settings.gradle.kts", "rootProject.name = \"gateway\"\nincludeBuild(\"../../../gradle-lib\")\n")
	write("gradle-app/services/gateway/build.gradle.kts", `
// implementation("com.suite.platform:commented-out:1.0.0")
dependencies {
    implementation("com.suite.platform:common-model:1.2.0")
    api(project(":gradle-crypto"))
}
`)

	// 5. Rust 嵌套 Cargo.toml（含 workspace.dependencies，跳过 target）。
	write("rust-core/crates/core/Cargo.toml", "[package]\nname = \"suite_rs_core\"\nversion = \"0.1.0\"\n")
	write("rust-agent/Cargo.toml", "[workspace.dependencies]\nsuite_rs_core = { path = \"../rust-core/crates/core\" }\n")
	write("rust-agent/target/debug/Cargo.toml", "[package]\nname = \"ignored\"\n[dependencies]\nsuite_rs_unused = \"0.1\"\n")

	// 6. .NET 嵌套 *.csproj（ProjectReference 兼容 Windows 反斜杠 + PackageReference，跳过 bin/obj）。
	write("dotnet-core/src/Suite.Core/Suite.Core.csproj", `<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <PackageId>Suite.Core.Lib</PackageId>
    <AssemblyName>Suite.Core</AssemblyName>
  </PropertyGroup>
</Project>`)
	write("dotnet-api/src/Suite.Api/Suite.Api.csproj", `<Project Sdk="Microsoft.NET.Sdk">
  <ItemGroup>
    <ProjectReference Include="..\..\..\dotnet-core\src\Suite.Core\Suite.Core.csproj" />
  </ItemGroup>
</Project>`)
	write("dotnet-worker/src/Suite.Worker/Suite.Worker.csproj", `<Project Sdk="Microsoft.NET.Sdk">
  <ItemGroup>
    <PackageReference Include="Suite.Core.Lib" Version="1.0.0" />
  </ItemGroup>
</Project>`)
	write("dotnet-api/obj/Debug/Fake.csproj", `<Project><ItemGroup><PackageReference Include="Suite.Core.Lib" /></ItemGroup></Project>`)

	projects := []domain.WorkspaceProject{
		{ID: "go-core", Path: "go-core", Type: "library", Language: "go"},
		{ID: "go-host", Path: "go-host", Type: "backend", Language: "go"},
		{ID: "go-worker", Path: "go-worker", Type: "backend", Language: "go"},
		{ID: "unused-go", Path: "unused-go", Type: "library", Language: "go"},
		{ID: "ui-shared", Path: "ui-shared", Type: "library", Language: "typescript"},
		{ID: "web-portal", Path: "web-portal", Type: "frontend", Language: "typescript"},
		{ID: "unused-ui", Path: "unused-ui", Type: "library", Language: "typescript"},
		{ID: "py-sdk", Path: "py-sdk", Type: "library", Language: "python"},
		{ID: "py-utils", Path: "py-utils", Type: "library", Language: "python"},
		{ID: "py-service", Path: "py-service", Type: "backend", Language: "python"},
		{ID: "py-cli", Path: "py-cli", Type: "backend", Language: "python"},
		{ID: "jvm-common", Path: "jvm-common", Type: "library", Language: "java"},
		{ID: "gradle-lib", Path: "gradle-lib", Type: "library", Language: "kotlin"},
		{ID: "gradle-app", Path: "gradle-app", Type: "backend", Language: "kotlin"},
		{ID: "rust-core", Path: "rust-core", Type: "library", Language: "rust"},
		{ID: "rust-agent", Path: "rust-agent", Type: "service", Language: "rust"},
		{ID: "dotnet-core", Path: "dotnet-core", Type: "library", Language: "csharp"},
		{ID: "dotnet-api", Path: "dotnet-api", Type: "backend", Language: "csharp"},
		{ID: "dotnet-worker", Path: "dotnet-worker", Type: "backend", Language: "csharp"},
	}

	deps, shared := ScanStaticDependencies(root, projects, "en-US")
	depSet := make(map[string]string, len(deps))
	for _, d := range deps {
		require.NotEqual(t, d.FromProjectID, d.To.Value, "must never emit self-loop")
		depSet[d.FromProjectID+"->"+d.To.Value] = d.Reason
	}

	// 验证各主流生态的嵌套清单依赖全部准确识别。
	require.Contains(t, depSet["go-host->go-core"], "go.mod require example.com/suite/go-core")
	require.Contains(t, depSet["go-worker->go-core"], "go.mod replace example.com/legacy => ../../../go-core")
	require.NotContains(t, depSet, "go-host->unused-go", "vendor and hidden manifests must be skipped")

	require.Contains(t, depSet["web-portal->ui-shared"], "package.json dependencies @suite/components")
	require.NotContains(t, depSet, "web-portal->unused-ui", "node_modules and dist manifests must be skipped")

	require.Contains(t, depSet["py-service->py-sdk"], "pyproject.toml suite-core-sdk")
	require.Contains(t, depSet["py-service->py-utils"], "path ../../../py-utils")
	require.Contains(t, depSet["py-cli->py-sdk"], "pyproject.toml")

	require.Contains(t, depSet["gradle-app->jvm-common"], "build.gradle.kts com.suite.platform:common-model")
	require.Contains(t, depSet["gradle-app->gradle-lib"], "includeBuild ../../../gradle-lib")

	require.Contains(t, depSet["rust-agent->rust-core"], "Cargo.toml suite_rs_core")

	require.Contains(t, depSet["dotnet-api->dotnet-core"], "Suite.Api.csproj ProjectReference")
	require.Contains(t, depSet["dotnet-worker->dotnet-core"], "Suite.Worker.csproj PackageReference Suite.Core.Lib")

	// go-core、py-sdk、dotnet-core 均被 >=2 个子项目依赖，应自动进入 Shared。
	sharedByPath := make(map[string]domain.WorkspacePath, len(shared))
	for _, s := range shared {
		sharedByPath[s.Path] = s
	}
	require.Contains(t, sharedByPath, "go-core")
	require.Equal(t, []string{"go-host", "go-worker"}, sharedByPath["go-core"].Consumers)
	require.Contains(t, sharedByPath, "py-sdk")
	require.Equal(t, []string{"py-service", "py-cli"}, sharedByPath["py-sdk"].Consumers)
	require.Contains(t, sharedByPath, "dotnet-core")
	require.Equal(t, []string{"dotnet-api", "dotnet-worker"}, sharedByPath["dotnet-core"].Consumers)
}

func TestScanStaticDependenciesHandlesSymlinkLoopsAndMutualCycles(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	// 互依循环：svc-a <-> svc-b（跨生态嵌套清单 + Go 互引）
	write("svc-a/go.mod", "module example.com/cycle/svc-a\n\ngo 1.26\n")
	write("svc-a/plugins/bridge/go.mod", "module example.com/cycle/svc-a/bridge\n\nrequire example.com/cycle/svc-b v1.0.0\n")
	write("svc-a/services/py/pyproject.toml", "[project]\nname = \"svc-a-py\"\ndependencies = [\"svc-b-py>=1.0\"]\n")

	write("svc-b/go.mod", "module example.com/cycle/svc-b\n\ngo 1.26\n\nrequire example.com/cycle/svc-a v1.0.0\n")
	write("svc-b/packages/sdk/pyproject.toml", "[project]\nname = \"svc-b-py\"\ndependencies = [\"svc-a-py>=1.0\"]\n")

	// 在子项目内部构造目录符号链接循环（指向父目录与工作区根目录），验证递归扫描不会陷入死循环。
	if runtime.GOOS != "windows" {
		require.NoError(t, os.Symlink(filepath.Join(root, "svc-a"), filepath.Join(root, "svc-a", "plugins", "loop-self")))
		require.NoError(t, os.Symlink(root, filepath.Join(root, "svc-b", "loop-root")))
	}

	projects := []domain.WorkspaceProject{
		{ID: "svc-a", Path: "svc-a", Type: "backend", Language: "go"},
		{ID: "svc-b", Path: "svc-b", Type: "backend", Language: "go"},
	}

	deps, shared := ScanStaticDependencies(root, projects, "en-US")
	require.Empty(t, shared, "single consumer each should not mark Shared")
	require.Len(t, deps, 2)
	depByEdge := make(map[string]string, len(deps))
	for _, d := range deps {
		require.NotEqual(t, d.FromProjectID, d.To.Value, "must never produce self-dependency")
		depByEdge[d.FromProjectID+"->"+d.To.Value] = d.Reason
	}
	require.Contains(t, depByEdge["svc-a->svc-b"], "go.mod require example.com/cycle/svc-b")
	require.Contains(t, depByEdge["svc-a->svc-b"], "pyproject.toml svc-b-py")
	require.Contains(t, depByEdge["svc-b->svc-a"], "go.mod require example.com/cycle/svc-a")
	require.Contains(t, depByEdge["svc-b->svc-a"], "pyproject.toml svc-a-py")

	// 验证互依结果可安全通过画像丰富与校验。
	profile := &domain.WorkspaceProfile{
		Name:     "cycle-ws",
		RootPath: root,
		Projects: projects,
	}
	EnrichProfileWithStaticDependencies(profile, "en-US")
	reconciled, err := ReconcileProfile(profile, profile)
	require.NoError(t, err)
	require.Len(t, reconciled.Dependencies, 2)
}

func TestScanStaticDependenciesTwoTierOwnershipProtectsRootFromNestedCollision(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	// 1. Go: shared-go 根清单声明 example.com/platform/shared，而 app-with-nested 内部嵌套子目录也声明同名模块；
	// 两级归属必须保证根清单绝对优先，nested 绝不能撞毁 shared-go 的归属。
	write("shared-go/go.mod", "module example.com/platform/shared\n\ngo 1.26\n")
	write("app-with-nested/go.mod", "module example.com/platform/app-a\n\ngo 1.26\n")
	write("app-with-nested/nested/copy/go.mod", "module example.com/platform/shared\n\ngo 1.26\n")
	write("app-with-nested/plugins/billing/go.mod", "module example.com/platform/app-a/billing\n\nrequire example.com/platform/shared v1.0.0\n")
	write("consumer-go/go.mod", "module example.com/platform/consumer\n\nrequire example.com/platform/shared v1.0.0\n")

	// 2. Node/TS: ui-workspace 通过根 package.json workspaces 显式声明 packages/tokens 为一级成员；
	// 另一仓嵌套同名 @acme/tokens 不能撞毁其一级归属。
	write("ui-workspace/package.json", `{"name":"ui-root","private":true,"workspaces":["packages/*"]}`)
	write("ui-workspace/packages/tokens/package.json", `{"name":"@acme/tokens","version":"1.0.0"}`)
	write("other-web/package.json", `{"name":"other-web","version":"1.0.0"}`)
	write("other-web/internal/embed/package.json", `{"name":"@acme/tokens","version":"0.0.1"}`)
	write("portal-web/package.json", `{"name":"portal-web","dependencies":{"@acme/tokens":"^1.0.0"}}`)

	// 3. Rust: cargo-ws 通过根 Cargo.toml [workspace].members 显式声明 crates/proto 为一级成员；
	// 另一仓嵌套同名 crate 不能撞毁其归属。
	write("cargo-ws/Cargo.toml", "[workspace]\nmembers = [\"crates/*\"]\n")
	write("cargo-ws/crates/proto/Cargo.toml", "[package]\nname = \"acme_proto\"\nversion = \"0.1.0\"\n")
	write("other-rs/Cargo.toml", "[package]\nname = \"other_rs\"\nversion = \"0.1.0\"\n")
	write("other-rs/extra/proto/Cargo.toml", "[package]\nname = \"acme_proto\"\nversion = \"0.0.1\"\n")
	write("consumer-rs/Cargo.toml", "[package]\nname = \"consumer_rs\"\n[dependencies]\nacme_proto = \"0.1\"\n")

	// 4. Python: py-ws 通过 [tool.uv.workspace].members 声明 packages/sdk 为一级成员。
	write("py-ws/pyproject.toml", "[tool.uv.workspace]\nmembers = [\"packages/*\"]\n")
	write("py-ws/packages/sdk/pyproject.toml", "[project]\nname = \"acme-py-sdk\"\nversion = \"1.0.0\"\n")
	write("other-py/pyproject.toml", "[project]\nname = \"other-py\"\nversion = \"1.0.0\"\n")
	write("other-py/bundled/sdk/pyproject.toml", "[project]\nname = \"acme-py-sdk\"\nversion = \"0.1.0\"\n")
	write("consumer-py/pyproject.toml", "[project]\nname = \"consumer-py\"\ndependencies = [\"acme-py-sdk>=1.0\"]\n")

	projects := []domain.WorkspaceProject{
		{ID: "shared-go", Path: "shared-go", Type: "library", Language: "go"},
		{ID: "app-with-nested", Path: "app-with-nested", Type: "backend", Language: "go"},
		{ID: "consumer-go", Path: "consumer-go", Type: "backend", Language: "go"},
		{ID: "ui-workspace", Path: "ui-workspace", Type: "library", Language: "typescript"},
		{ID: "other-web", Path: "other-web", Type: "frontend", Language: "typescript"},
		{ID: "portal-web", Path: "portal-web", Type: "frontend", Language: "typescript"},
		{ID: "cargo-ws", Path: "cargo-ws", Type: "library", Language: "rust"},
		{ID: "other-rs", Path: "other-rs", Type: "service", Language: "rust"},
		{ID: "consumer-rs", Path: "consumer-rs", Type: "service", Language: "rust"},
		{ID: "py-ws", Path: "py-ws", Type: "library", Language: "python"},
		{ID: "other-py", Path: "other-py", Type: "backend", Language: "python"},
		{ID: "consumer-py", Path: "consumer-py", Type: "backend", Language: "python"},
	}

	deps, _ := ScanStaticDependencies(root, projects, "en-US")
	edges := make(map[string]string, len(deps))
	for _, d := range deps {
		edges[d.FromProjectID+"->"+d.To.Value] = d.Reason
	}

	require.Contains(t, edges, "consumer-go->shared-go")
	require.Contains(t, edges, "app-with-nested->shared-go")
	require.NotContains(t, edges, "consumer-go->app-with-nested")

	require.Contains(t, edges, "portal-web->ui-workspace")
	require.NotContains(t, edges, "portal-web->other-web")

	require.Contains(t, edges, "consumer-rs->cargo-ws")
	require.NotContains(t, edges, "consumer-rs->other-rs")

	require.Contains(t, edges, "consumer-py->py-ws")
	require.NotContains(t, edges, "consumer-py->other-py")
}

func TestScanStaticDependenciesLocalOverrideDirsExcludedFromProviders(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	// 1. Go: svc-a 通过本地 replace 覆写第三方驱动到 ./local_patches/driver；
	// local_patches/driver 必须被标记为 localOverrideDir 禁止注册为 Provider，svc-b 引用该第三方驱动时绝不产生 svc-b -> svc-a 伪边。
	write("svc-a/go.mod", `module example.com/org/svc-a

go 1.26

require example.com/thirdparty/sql-driver v1.0.0

replace example.com/thirdparty/sql-driver => ./local_patches/driver
`)
	write("svc-a/local_patches/driver/go.mod", "module example.com/thirdparty/sql-driver\n\ngo 1.26\n")
	write("svc-b/go.mod", "module example.com/org/svc-b\n\nrequire example.com/thirdparty/sql-driver v1.0.0\n")

	// 2. Node: web-a 通过 file:./patched/router 本地覆写第三方包；web-b 正常引用第三方包不得误连 web-a。
	write("web-a/package.json", `{"name":"web-a","dependencies":{"thirdparty-router":"file:./patched/router"}}`)
	write("web-a/patched/router/package.json", `{"name":"thirdparty-router","version":"1.0.0"}`)
	write("web-b/package.json", `{"name":"web-b","dependencies":{"thirdparty-router":"^1.0.0"}}`)

	// 3. Rust: rs-a 通过 [patch.crates-io] 本地覆写第三方 crate；rs-b 引用该 crate 不得误连 rs-a。
	write("rs-a/Cargo.toml", "[package]\nname = \"rs_a\"\nversion = \"0.1.0\"\n\n[patch.crates-io]\nthirdparty_tls = { path = \"./vendor_patch/tls\" }\n")
	write("rs-a/vendor_patch/tls/Cargo.toml", "[package]\nname = \"thirdparty_tls\"\nversion = \"0.1.0\"\n")
	write("rs-b/Cargo.toml", "[package]\nname = \"rs_b\"\nversion = \"0.1.0\"\n[dependencies]\nthirdparty_tls = \"0.1\"\n")

	// 4. Python: py-a 通过 [tool.uv.sources] 本地路径覆写第三方包；py-b 引用该包不得误连 py-a。
	write("py-a/pyproject.toml", "[project]\nname = \"py-a\"\ndependencies = [\"thirdparty-orm\"]\n\n[tool.uv.sources]\nthirdparty-orm = { path = \"./local_orm\" }\n")
	write("py-a/local_orm/pyproject.toml", "[project]\nname = \"thirdparty-orm\"\nversion = \"0.1.0\"\n")
	write("py-b/pyproject.toml", "[project]\nname = \"py-b\"\ndependencies = [\"thirdparty-orm>=0.1\"]\n")

	projects := []domain.WorkspaceProject{
		{ID: "svc-a", Path: "svc-a", Type: "backend", Language: "go"},
		{ID: "svc-b", Path: "svc-b", Type: "backend", Language: "go"},
		{ID: "web-a", Path: "web-a", Type: "frontend", Language: "typescript"},
		{ID: "web-b", Path: "web-b", Type: "frontend", Language: "typescript"},
		{ID: "rs-a", Path: "rs-a", Type: "service", Language: "rust"},
		{ID: "rs-b", Path: "rs-b", Type: "service", Language: "rust"},
		{ID: "py-a", Path: "py-a", Type: "backend", Language: "python"},
		{ID: "py-b", Path: "py-b", Type: "backend", Language: "python"},
	}

	deps, shared := ScanStaticDependencies(root, projects, "en-US")
	require.Empty(t, deps, "local override directories must never register as workspace providers")
	require.Empty(t, shared)
}

func TestScanStaticDependenciesSkipsTempTestExampleAndGitIgnoreKeepsProdSubManifests(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	write("lib-prod/go.mod", "module example.com/ws/lib-prod\n\ngo 1.26\n")
	write("lib-noise/go.mod", "module example.com/ws/lib-noise\n\ngo 1.26\n")

	// app-main 的 .gitignore 排除 scratch_work/ 与 generated_sub/；
	// tmp/temp/test/tests/examples/demo 下的清单必须全部跳过，但生产子目录 services/worker/go.mod 仍作为 Consumer 贡献出边。
	write("app-main/.gitignore", "scratch_work/\ngenerated_sub/\n")
	write("app-main/go.mod", "module example.com/ws/app-main\n\ngo 1.26\n")
	write("app-main/services/worker/go.mod", "module example.com/ws/app-main/worker\n\nrequire example.com/ws/lib-prod v1.0.0\n")
	for _, skippedDir := range []string{"tmp", "temp", "test", "tests", "examples", "demo", "scratch_work", "generated_sub"} {
		write("app-main/"+skippedDir+"/sub/go.mod", "module example.com/ws/noise/"+skippedDir+"\n\nrequire example.com/ws/lib-noise v1.0.0\n")
	}

	projects := []domain.WorkspaceProject{
		{ID: "app-main", Path: "app-main", Type: "backend", Language: "go"},
		{ID: "lib-prod", Path: "lib-prod", Type: "library", Language: "go"},
		{ID: "lib-noise", Path: "lib-noise", Type: "library", Language: "go"},
	}

	deps, _ := ScanStaticDependencies(root, projects, "en-US")
	require.Len(t, deps, 1)
	require.Equal(t, "app-main", deps[0].FromProjectID)
	require.Equal(t, "lib-prod", deps[0].To.Value)
	require.Contains(t, deps[0].Reason, "example.com/ws/lib-prod")
}

func TestScanStaticDependenciesSymlinkLocalOverrideNeverEscapesAsProvider(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test requires unix permissions")
	}
	require.NoError(t, i18n.Init("en-US"))

	base := t.TempDir()
	realWorkspace := filepath.Join(base, "real-ws")
	linkWorkspace := filepath.Join(base, "link-ws")
	require.NoError(t, os.MkdirAll(realWorkspace, 0o755))
	require.NoError(t, os.Symlink(realWorkspace, linkWorkspace))

	write := func(rel, content string) {
		p := filepath.Join(realWorkspace, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	// 通过软链工作区根目录访问，且 svc-a 内部还通过软链 ./override_link -> ./real_fork 指向本地 replace 目标。
	write("svc-a/go.mod", `module example.com/org/svc-a

go 1.26

require example.com/thirdparty/driver v1.0.0

replace example.com/thirdparty/driver => ./override_link
`)
	write("svc-a/real_fork/go.mod", "module example.com/thirdparty/driver\n\ngo 1.26\n")
	require.NoError(t, os.Symlink(filepath.Join(realWorkspace, "svc-a", "real_fork"), filepath.Join(realWorkspace, "svc-a", "override_link")))
	write("svc-b/go.mod", "module example.com/org/svc-b\n\nrequire example.com/thirdparty/driver v1.0.0\n")

	projects := []domain.WorkspaceProject{
		{ID: "svc-a", Path: "svc-a", Type: "backend", Language: "go"},
		{ID: "svc-b", Path: "svc-b", Type: "backend", Language: "go"},
	}

	deps, shared := ScanStaticDependencies(linkWorkspace, projects, "en-US")
	require.Empty(t, deps, "symlinked local replace override must never escape as global provider")
	require.Empty(t, shared)
}

func TestScanStaticDependenciesPNPMWorkspaceNegationExcludesForkFromPrimary(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	// canonical-ui 根清单声明 @acme/tokens；monorepo-web 的 pnpm-workspace.yaml 先写 packages/* 再写 !packages/legacy-fork。
	// 两阶段否定排除必须把 legacy-fork 移出 primaryDirs，防止其撞毁 canonical-ui 的根级归属。
	write("canonical-ui/package.json", `{"name":"@acme/tokens","version":"2.0.0"}`)
	write("monorepo-web/pnpm-workspace.yaml", "packages:\n  - 'packages/*'\n  - '!packages/legacy-fork'\n")
	write("monorepo-web/package.json", `{"name":"monorepo-web","private":true}`)
	write("monorepo-web/packages/app/package.json", `{"name":"@acme/app","dependencies":{"@acme/tokens":"^2.0.0"}}`)
	write("monorepo-web/packages/legacy-fork/package.json", `{"name":"@acme/tokens","version":"0.1.0"}`)
	write("consumer-web/package.json", `{"name":"consumer-web","dependencies":{"@acme/tokens":"^2.0.0"}}`)

	projects := []domain.WorkspaceProject{
		{ID: "canonical-ui", Path: "canonical-ui", Type: "library", Language: "typescript"},
		{ID: "monorepo-web", Path: "monorepo-web", Type: "frontend", Language: "typescript"},
		{ID: "consumer-web", Path: "consumer-web", Type: "frontend", Language: "typescript"},
	}

	deps, _ := ScanStaticDependencies(root, projects, "en-US")
	edges := make(map[string]string, len(deps))
	for _, d := range deps {
		edges[d.FromProjectID+"->"+d.To.Value] = d.Reason
	}
	require.Contains(t, edges, "consumer-web->canonical-ui")
	require.Contains(t, edges, "monorepo-web->canonical-ui")
	require.NotContains(t, edges, "consumer-web->monorepo-web")
}

func TestScanStaticDependenciesGoWorkPrimaryMemberPreservedWithLocalReplace(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	// go-suite 显式通过 go.work 声明 ./pkg-sdk 为一级成员，同时 root go.mod 对 ./pkg-sdk 和非 go.work 的 ./local_fork 都写了本地 replace。
	write("go-suite/go.work", "go 1.26\n\nuse (\n\t.\n\t./pkg-sdk\n)\n")
	write("go-suite/go.mod", `module example.com/suite/root

go 1.26

require (
	example.com/suite/sdk v0.0.0
	example.com/thirdparty/fork v1.0.0
)

replace (
	example.com/suite/sdk => ./pkg-sdk
	example.com/thirdparty/fork => ./local_fork
)
`)
	write("go-suite/pkg-sdk/go.mod", "module example.com/suite/sdk\n\ngo 1.26\n")
	write("go-suite/local_fork/go.mod", "module example.com/thirdparty/fork\n\ngo 1.26\n")
	write("consumer-sdk/go.mod", "module example.com/consumer/sdk\n\nrequire example.com/suite/sdk v0.1.0\n")
	write("consumer-fork/go.mod", "module example.com/consumer/fork\n\nrequire example.com/thirdparty/fork v1.0.0\n")

	projects := []domain.WorkspaceProject{
		{ID: "go-suite", Path: "go-suite", Type: "library", Language: "go"},
		{ID: "consumer-sdk", Path: "consumer-sdk", Type: "backend", Language: "go"},
		{ID: "consumer-fork", Path: "consumer-fork", Type: "backend", Language: "go"},
	}

	deps, _ := ScanStaticDependencies(root, projects, "en-US")
	edges := make(map[string]string, len(deps))
	for _, d := range deps {
		edges[d.FromProjectID+"->"+d.To.Value] = d.Reason
	}
	require.Contains(t, edges, "consumer-sdk->go-suite", "explicit go.work primary member should remain provider even when locally replaced")
	require.NotContains(t, edges, "consumer-fork->go-suite", "non-go.work local replace fork must still be excluded as localOverrideDir")
}

func TestStaticDependencyRefreshPrunesStaleEdgesAndAutoSharedAcrossEnrichMergeAndReconcile(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	// 真实 CA 风格场景：ca_admin 仅通过本地 replace 覆盖第三方 mysql 驱动，不应成为其他子项目依赖目标；
	// core-engine 被 ca-admin、ra-admin、kmc-admin 共同依赖，应保留为多消费方 Shared。
	write("core-engine/go.mod", "module gitlab.example.com/group/core-engine.git\n\ngo 1.26\n")
	write("ca_admin/go.mod", `module ca_admin

go 1.26

require (
	github.com/go-sql-driver/mysql v1.9.3
	gitlab.example.com/group/core-engine.git v1.0.0
)

replace github.com/go-sql-driver/mysql => ./plugins/ca_manage/pkg/go-sql-driver-mysql
`)
	write("ca_admin/plugins/ca_manage/pkg/go-sql-driver-mysql/go.mod", "module github.com/go-sql-driver/mysql\n\ngo 1.21\n")
	write("ra_admin/go.mod", `module ra_admin

go 1.26

require (
	github.com/go-sql-driver/mysql v1.9.3
	gitlab.example.com/group/core-engine.git v1.0.0
)
`)
	write("kmc_admin/go.mod", `module kmc_admin

go 1.26

require (
	github.com/go-sql-driver/mysql v1.9.3
	gitlab.example.com/group/core-engine.git v1.0.0
)
`)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "proto"), 0o755))

	projects := []domain.WorkspaceProject{
		{ID: "ca-admin", Path: "ca_admin", Type: "backend", Language: "go"},
		{ID: "ra-admin", Path: "ra_admin", Type: "backend", Language: "go"},
		{ID: "kmc-admin", Path: "kmc_admin", Type: "backend", Language: "go"},
		{ID: "core-engine", Path: "core-engine", Type: "library", Language: "go"},
	}

	staleAutoDesc := i18n.GetForLocale("zh-CN", "WorkspaceSharedMultiConsumerDescription")
	staleDeps := []domain.WorkspaceDependency{
		{
			FromProjectID: "ra-admin",
			To:            domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "ca-admin"},
			Reason:        "go.mod require github.com/go-sql-driver/mysql",
		},
		{
			FromProjectID: "kmc-admin",
			To:            domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "ca-admin"},
			Reason:        "go.mod require github.com/go-sql-driver/mysql",
		},
		{
			FromProjectID: "ra-admin",
			To:            domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "kmc-admin"},
			Reason:        "App.csproj ProjectReference ../kmc_admin/Kmc.csproj",
		},
		{
			FromProjectID: "ra-admin",
			To:            domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "kmc-admin"},
			Reason:        "手工声明的运行时 HTTP 调用依赖",
		},
	}
	staleShared := []domain.WorkspacePath{
		{
			Path:             "ca_admin",
			Description:      staleAutoDesc,
			Producers:        []string{"ca-admin"},
			Consumers:        []string{"ra-admin", "kmc-admin"},
			AffectedProjects: []string{"ca-admin", "ra-admin", "kmc-admin"},
		},
		{
			Path:             "proto",
			Description:      "手工维护的跨服务共享协议目录",
			Consumers:        []string{"ca-admin", "ra-admin"},
			AffectedProjects: []string{"ca-admin", "ra-admin"},
		},
	}

	// 1. 直接在旧画像上刷新 EnrichProfileWithStaticDependencies 应自愈：清掉过期静态边与过期 ca_admin Shared，保留手工项。
	directProfile := &domain.WorkspaceProfile{
		Name:         "ca-ws",
		RootPath:     root,
		Projects:     projects,
		Dependencies: append([]domain.WorkspaceDependency(nil), staleDeps...),
		Shared:       append([]domain.WorkspacePath(nil), staleShared...),
	}
	EnrichProfileWithStaticDependencies(directProfile, "zh-CN")

	assertHealed := func(label string, p *domain.WorkspaceProfile) {
		t.Helper()
		edges := make(map[string]string, len(p.Dependencies))
		for _, d := range p.Dependencies {
			edges[d.FromProjectID+"->"+d.To.Value] = d.Reason
		}
		require.NotContains(t, edges, "ra-admin->ca-admin", "%s: stale mysql->ca-admin edge must be pruned", label)
		require.NotContains(t, edges, "kmc-admin->ca-admin", "%s: stale mysql->ca-admin edge must be pruned", label)
		require.Contains(t, edges, "ca-admin->core-engine", "%s: fresh core-engine edge must exist", label)
		require.Contains(t, edges, "ra-admin->core-engine", "%s: fresh core-engine edge must exist", label)
		require.Contains(t, edges, "kmc-admin->core-engine", "%s: fresh core-engine edge must exist", label)
		require.Equal(t, "手工声明的运行时 HTTP 调用依赖", edges["ra-admin->kmc-admin"], "%s: manual non-manifest dep must be preserved", label)

		sharedByPath := make(map[string]domain.WorkspacePath, len(p.Shared))
		for _, s := range p.Shared {
			sharedByPath[s.Path] = s
		}
		require.NotContains(t, sharedByPath, "ca_admin", "%s: stale auto-derived ca_admin Shared must be pruned", label)
		require.Contains(t, sharedByPath, "core-engine", "%s: fresh core-engine Shared must exist", label)
		require.Equal(t, []string{"ca-admin", "ra-admin", "kmc-admin"}, sharedByPath["core-engine"].Consumers)
		require.Contains(t, sharedByPath, "proto", "%s: manual Shared path must be preserved", label)
		require.Equal(t, "手工维护的跨服务共享协议目录", sharedByPath["proto"].Description)
	}

	assertHealed("EnrichProfileWithStaticDependencies", directProfile)

	// 2. 模拟普通 sync 读取旧 workspace-profile.json：MergeStoredWorkspaceProfile 与 ReconcileProfile 也必须自愈。
	baseProfile := &domain.WorkspaceProfile{
		Name:     "ca-ws",
		RootPath: root,
		Projects: projects,
	}
	EnrichProfileWithStaticDependencies(baseProfile, "zh-CN")

	storedProfile := &domain.WorkspaceProfile{
		Name:         "ca-ws",
		RootPath:     root,
		Summary:      "历史持久化摘要",
		Projects:     projects,
		Dependencies: append([]domain.WorkspaceDependency(nil), staleDeps...),
		Shared:       append([]domain.WorkspacePath(nil), staleShared...),
	}

	merged := MergeStoredWorkspaceProfile(baseProfile, storedProfile)
	assertHealed("MergeStoredWorkspaceProfile", merged)
	require.Equal(t, "历史持久化摘要", merged.Summary)

	reconciled, err := ReconcileProfile(baseProfile, storedProfile)
	require.NoError(t, err)
	assertHealed("ReconcileProfile", reconciled)
	require.Equal(t, "历史持久化摘要", reconciled.Summary)
}
