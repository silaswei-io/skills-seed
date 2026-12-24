//go:build windows

package progress

import (
	"os"
	"strconv"
)

func currentTerminalWidth() int {
	if cols, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && cols > 0 {
		return cols
	}
	return 80
}
