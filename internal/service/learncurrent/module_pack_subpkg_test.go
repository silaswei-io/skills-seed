package learncurrent

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/stretchr/testify/require"
)

func TestRebalanceMultiSubpackageRankingRoundRobinGuarantee(t *testing.T) {
	modPath := "plugins/kmc/internal/logic"
	ranked := make([]string, 0, 45)
	scores := make(map[string]int, 45)

	// 两个大子包占据前 37 个高分位。
	for i := 0; i < 25; i++ {
		f := fmt.Sprintf("%s/alpha/a_%02d.go", modPath, i)
		ranked = append(ranked, f)
		scores[f] = 95 - i
	}
	for i := 0; i < 12; i++ {
		f := fmt.Sprintf("%s/beta/b_%02d.go", modPath, i)
		ranked = append(ranked, f)
		scores[f] = 90 - i
	}
	// 8 个小业务子包各 1 个入口文件，得分低于大子包（原本全被挤出 detailCap=21 与 repCap=29）。
	smallSubpkgs := []string{"connverify", "keyops", "keystore", "keyrestore", "masterkey", "cadevice", "sysinit", "system"}
	for idx, sub := range smallSubpkgs {
		f := fmt.Sprintf("%s/%s/entry.go", modPath, sub)
		ranked = append(ranked, f)
		scores[f] = 50 - idx
	}

	detailCap := adaptiveDetailedFileLimit(len(ranked))
	got := rebalanceMultiSubpackageRanking(modPath, ranked, scores, detailCap)
	require.Len(t, got, len(ranked))

	// 1. 全部 10 个直属子包必须在前 10 位各保底拿到自己的最高分入口文件。
	topSubpkgs := make(map[string]string, 10)
	for _, f := range got[:10] {
		sub := directModuleSubpackage(modPath, f)
		require.NotEmpty(t, sub)
		_, dup := topSubpkgs[sub]
		require.False(t, dup, "round-robin pass must pick at most 1 guaranteed file per subpackage")
		topSubpkgs[sub] = f
	}
	require.Equal(t, modPath+"/alpha/a_00.go", topSubpkgs["alpha"])
	require.Equal(t, modPath+"/beta/b_00.go", topSubpkgs["beta"])
	for _, sub := range smallSubpkgs {
		require.Equal(t, fmt.Sprintf("%s/%s/entry.go", modPath, sub), topSubpkgs[sub])
	}

	// 2. 剩余配额严格按原排序回填且不丢不重。
	seen := make(map[string]bool, len(got))
	for _, f := range got {
		require.False(t, seen[f], "duplicate file %s", f)
		seen[f] = true
	}
	require.Equal(t, modPath+"/alpha/a_01.go", got[10])

	// 3. 重复调用保持字节级确定性。
	gotAgain := rebalanceMultiSubpackageRanking(modPath, ranked, scores, detailCap)
	require.Equal(t, got, gotAgain)
}

func TestRebalanceMultiSubpackageRankingNoOpWhenFlatOrUnderCap(t *testing.T) {
	// 扁平目录（0 个直属子包）保持原序。
	flat := make([]string, 30)
	flatScores := make(map[string]int, 30)
	for i := range flat {
		flat[i] = fmt.Sprintf("server/middleware/mw_%02d.go", i)
		flatScores[flat[i]] = 100 - i
	}
	require.Equal(t, flat, rebalanceMultiSubpackageRanking("server/middleware", flat, flatScores, 18))

	// 仅 1 个直属子包 + 根文件，不触发多子包轮询。
	singleSub := make([]string, 30)
	singleScores := make(map[string]int, 30)
	for i := range singleSub {
		if i < 20 {
			singleSub[i] = fmt.Sprintf("server/svc/root_%02d.go", i)
		} else {
			singleSub[i] = fmt.Sprintf("server/svc/sub/s_%02d.go", i)
		}
		singleScores[singleSub[i]] = 100 - i
	}
	require.Equal(t, singleSub, rebalanceMultiSubpackageRanking("server/svc", singleSub, singleScores, 18))

	// 多子包但总数不超过 detailCap 时保持原序。
	underCap := []string{
		"mod/a/f1.go", "mod/a/f2.go", "mod/b/f1.go", "mod/c/f1.go",
	}
	underScores := map[string]int{
		"mod/a/f1.go": 90,
		"mod/a/f2.go": 80,
		"mod/b/f1.go": 60,
		"mod/c/f1.go": 50,
	}
	require.Equal(t, underCap, rebalanceMultiSubpackageRanking("mod", underCap, underScores, 18))
}

func TestBuildModuleStructuralPackMultiSubpackageGuaranteesSmallSubpackages(t *testing.T) {
	root := t.TempDir()
	modPath := "plugins/kmc/internal/logic"

	var modFiles []string
	var indexFiles []codegraph.File
	var indexNodes []codegraph.Node
	fileToMod := make(map[string]string)

	writeGoFile := func(rel, pkg, sym string, extraFuncs int, inDegree int) {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(abs), 0o755))
		content := fmt.Sprintf("package %s\n\ntype %s struct{}\n\nfunc (x *%s) Execute() error { return nil }\n", pkg, sym, sym)
		for i := 0; i < extraFuncs; i++ {
			content += fmt.Sprintf("func Helper%d() int { return %d }\n", i, i)
		}
		require.NoError(t, os.WriteFile(abs, []byte(content), 0o644))

		modFiles = append(modFiles, rel)
		fileToMod[rel] = modPath
		indexFiles = append(indexFiles, codegraph.File{Path: rel, Language: "go"})
		indexNodes = append(indexNodes,
			codegraph.Node{
				ID:                rel + ":" + sym,
				Kind:              "struct",
				Name:              sym,
				Path:              rel,
				Line:              3,
				EndLine:           3,
				Exported:          true,
				CrossFileInDegree: inDegree,
			},
			codegraph.Node{
				ID:                rel + ":Execute",
				Kind:              "method",
				Name:              "Execute",
				Parent:            sym,
				ParentKind:        "struct",
				Path:              rel,
				Line:              5,
				EndLine:           5,
				Exported:          true,
				CrossFileInDegree: inDegree,
			},
		)
	}

	// 两个大子包各 15 个高分文件（共 30 文件，远超 detailCap 与 repCap）。
	for i := 0; i < 15; i++ {
		writeGoFile(fmt.Sprintf("%s/hsmdevice/op_%02d.go", modPath, i), "hsmdevice", fmt.Sprintf("HsmOp%02d", i), 6, 8)
		writeGoFile(fmt.Sprintf("%s/systemcert/cert_%02d.go", modPath, i), "systemcert", fmt.Sprintf("CertOp%02d", i), 6, 7)
	}
	// 5 个低文件数业务子包，各 1 个核心入口文件。
	smallEntries := []struct {
		sub  string
		file string
		sym  string
	}{
		{"connverify", "kmc_signature.go", "KmcSignature"},
		{"keyops", "consume.go", "Consume"},
		{"keystore", "generate.go", "Generate"},
		{"keyrestore", "restore.go", "Restore"},
		{"masterkey", "export.go", "ExportMasterKey"},
	}
	for _, item := range smallEntries {
		writeGoFile(fmt.Sprintf("%s/%s/%s", modPath, item.sub, item.file), item.sub, item.sym, 0, 1)
	}

	mod := candidateModule{
		ID:            "mod-logic",
		Path:          modPath,
		Files:         modFiles,
		Subpackages:   []string{"hsmdevice", "systemcert", "connverify", "keyops", "keystore", "keyrestore", "masterkey"},
		ExportedCount: len(indexNodes),
	}
	index := &codegraph.Index{
		Files: indexFiles,
		Nodes: indexNodes,
	}

	pack, err := buildModuleStructuralPack(root, index, mod, fileToMod, nil, nil)
	require.NoError(t, err)
	require.LessOrEqual(t, len(pack.Summary), modulePackMaxBytes, "module pack byte budget must stay strictly enforced")
	require.LessOrEqual(t, len(pack.Focus.EntryPaths), adaptiveRepresentativeFileLimit(len(modFiles)), "representative hard cap must not be relaxed")

	// 每个小业务子包的核心入口文件都必须被保底纳入代表文件与结构摘要，不再被大子包垄断挤出。
	entrySet := make(map[string]bool, len(pack.Focus.EntryPaths))
	for _, p := range pack.Focus.EntryPaths {
		entrySet[p] = true
	}
	for _, item := range smallEntries {
		rel := fmt.Sprintf("%s/%s/%s", modPath, item.sub, item.file)
		require.True(t, entrySet[rel], "small subpackage entry %s must be guaranteed in representative files", rel)
		require.Contains(t, pack.Summary, rel)
		require.Contains(t, pack.Summary, item.sym)
	}
}
