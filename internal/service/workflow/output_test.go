package workflow

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestWorkflowDescriptionUsesOptimizedContentSummary(t *testing.T) {
	workflow := domain.Workflow{
		ID:      "deploy",
		Name:    "deploy",
		Content: "# deploy\n\n## 适用场景\n发布流程覆盖上线前环境与产物核验，以及上线后的冒烟验证。\n\n## 步骤\n- 检查配置\n",
	}

	require.Equal(t, "发布流程覆盖上线前环境与产物核验，以及上线后的冒烟验证。", Summary(workflow, "zh-CN"))
}

func TestWorkflowDescriptionSkipsApplicabilityLabelLine(t *testing.T) {
	workflow := domain.Workflow{
		ID:      "requirement-analysis-workflow",
		Name:    "需求分析与方案生成工作流",
		Content: "# 需求分析与方案生成工作流\n\n## Applicability\n\n适用于以下场景：\n- 接收到新的功能需求清单\n- 收到重大变更或重构需求\n",
	}

	require.Equal(t, "接收到新的功能需求清单", Summary(workflow, "zh-CN"))
}

func TestRenderWorkflowOutputUsesLocalizedTemplate(t *testing.T) {
	workflow := domain.Workflow{
		ID:      "deploy",
		Name:    "Deploy",
		Content: "# Deploy\n\nRun smoke tests.",
		Scripts: []domain.WorkflowScript{{Path: "smoke.sh"}},
	}

	english, err := renderWorkflowOutput(workflow, "en-US")
	require.NoError(t, err)
	require.Contains(t, english, "## Scripts")
	require.NotContains(t, english, "## 上下文")

	chinese, err := renderWorkflowOutput(workflow, "zh-CN")
	require.NoError(t, err)
	require.Contains(t, chinese, "## 脚本")
}

func TestCopyWorkflowScriptsRejectsSymlinksAndPreservesPermissions(t *testing.T) {
	parent := t.TempDir()
	secretFile := filepath.Join(parent, "secret.yaml")
	require.NoError(t, os.WriteFile(secretFile, []byte("secret"), 0o600))

	workflowsRoot := filepath.Join(parent, "workflows")
	srcDir := filepath.Join(workflowsRoot, "deploy", "scripts")
	dstDir := filepath.Join(parent, "dst-scripts")
	require.NoError(t, os.MkdirAll(srcDir, 0o755))
	regularScript := filepath.Join(srcDir, "run.sh")
	require.NoError(t, os.WriteFile(regularScript, []byte("#!/bin/sh\necho ok\n"), 0o755))

	// 正常普通脚本应成功复制并保留权限。
	require.NoError(t, copyWorkflowScripts(workflowsRoot, srcDir, dstDir))
	copied := filepath.Join(dstDir, "run.sh")
	content, err := os.ReadFile(copied)
	require.NoError(t, err)
	require.Equal(t, "#!/bin/sh\necho ok\n", string(content))
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(copied)
		require.NoError(t, statErr)
		require.Equal(t, os.FileMode(0o755), info.Mode().Perm())
	}

	// 包含符号链接脚本时必须拒绝复制，防止外部文件物化写入目标目录。
	require.NoError(t, os.Symlink(secretFile, filepath.Join(srcDir, "leak.sh")))
	err = copyWorkflowScripts(workflowsRoot, srcDir, dstDir)
	require.Error(t, err)
	require.Contains(t, err.Error(), "symlink")
	require.NoFileExists(t, filepath.Join(dstDir, "leak.sh"))

	// srcDir 本身为符号链接也必须拒绝。
	linkedSrc := filepath.Join(workflowsRoot, "linked-wf", "scripts")
	require.NoError(t, os.MkdirAll(filepath.Dir(linkedSrc), 0o755))
	require.NoError(t, os.Symlink(parent, linkedSrc))
	err = copyWorkflowScripts(workflowsRoot, linkedSrc, dstDir)
	require.Error(t, err)
	require.Contains(t, err.Error(), "symlink")

	// 祖先目录 workflows/<id> 为指向外部的符号链接（scripts 本身非软链）也必须被权威根拦截。
	outsideWf := filepath.Join(parent, "outside-wf")
	require.NoError(t, os.MkdirAll(filepath.Join(outsideWf, "scripts"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outsideWf, "scripts", "evil.sh"), []byte("echo evil\n"), 0o755))
	require.NoError(t, os.Symlink(outsideWf, filepath.Join(workflowsRoot, "escape-wf")))
	err = copyWorkflowScripts(workflowsRoot, filepath.Join(workflowsRoot, "escape-wf", "scripts"), dstDir)
	require.Error(t, err)
	require.Contains(t, err.Error(), "symlink")
}
