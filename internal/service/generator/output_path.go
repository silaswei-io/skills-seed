package generator

import (
	"context"

	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
)

func (s *GeneratorService) projectRoot(ctx context.Context) string {
	if seedPath := runtimecontext.SeedPath(ctx); seedPath != "" {
		if root, err := projectpath.ProjectRootFromSeedPath(seedPath); err == nil && root != "" {
			return root
		}
	}
	if s.configRepo != nil {
		return stringx.FirstNonBlank(s.configRepo.GetProjectConfig().RootPath)
	}
	return ""
}

func (s *GeneratorService) resolveOutputPath(ctx context.Context, outputPath string) (string, error) {
	return projectpath.ResolveOutput(s.projectRoot(ctx), outputPath)
}
