package main

import (
	"io"
	"os"

	"github.com/silaswei-io/skills-seed/internal/bootstrap"
	"github.com/silaswei-io/skills-seed/internal/terminal/progress"
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
)

func main() {
	if err := execute(bootstrap.Run, os.Stderr); err != nil {
		os.Exit(1)
	}
}

func execute(run func() error, stderr io.Writer) error {
	if err := run(); err != nil {
		progress.ClearActiveProgress()
		ui.RenderError(stderr, err)
		return err
	}
	return nil
}
