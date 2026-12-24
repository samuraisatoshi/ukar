package icghttp

import (
	"fmt"
	"os"
)

// icgGraphFileName is the file icg.graph-view-export writes at the workspace root.
const icgGraphFileName = "icg-graph.html"

// writeInsideRoot writes name under dir through os.Root, so a link inside dir that points outside it
// (including one named like the export file) is refused instead of followed (CD-FSGRP-CONFINE-SYMLINK-ESCAPE).
func writeInsideRoot(dir, name string, data []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("icghttp: open workspace directory %s: %w", dir, err)
	}
	defer root.Close()
	if err := root.WriteFile(name, data, 0o644); err != nil {
		return fmt.Errorf("icghttp: write %s in %s: %w", name, dir, err)
	}
	return nil
}
