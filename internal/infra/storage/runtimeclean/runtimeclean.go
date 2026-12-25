package runtimeclean

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
)

// Path 返回 .skills-seed 下的 runtime 根目录。
func Path(seedPath string) string {
	return layout.New(seedPath).Runtime()
}

// Exists 报告 runtime 根目录是否存在。
func Exists(seedPath string) (bool, error) {
	info, err := os.Stat(Path(seedPath))
	if err == nil {
		return info.IsDir(), nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

// Clear 删除整个 runtime 根目录；清理前先将遗留的 runtime/generated-skills/*/manifest.json 原子迁入 cache/。
func Clear(seedPath string) error {
	if err := migrateLegacyGeneratedSkillManifests(seedPath); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Clean(Path(seedPath)))
}

func migrateLegacyGeneratedSkillManifests(seedPath string) error {
	if seedPath == "" {
		return nil
	}
	seedLayout := layout.New(seedPath)
	legacyRoot := seedLayout.Runtime("generated-skills")
	info, err := os.Lstat(legacyRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil
	}

	entries, err := os.ReadDir(legacyRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		target := entry.Name()
		if target == "" || target == "." || target == ".." || !filepath.IsLocal(target) {
			continue
		}
		legacyManifest := filepath.Join(legacyRoot, target, "manifest.json")
		legacyInfo, statErr := os.Lstat(legacyManifest)
		if statErr != nil || !legacyInfo.Mode().IsRegular() {
			continue
		}
		cacheManifest := seedLayout.Cache("generated-skills", target, "manifest.json")
		if _, cacheErr := os.Stat(cacheManifest); cacheErr == nil {
			continue
		}
		data, readErr := os.ReadFile(legacyManifest)
		if readErr != nil || !json.Valid(data) {
			continue
		}
		if err := fileio.WriteFileAtomic(cacheManifest, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
