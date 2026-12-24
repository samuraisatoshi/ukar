package main

import (
	"bufio"
	"fmt"
	"os"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// maybeOfferRemoveSource asks whether sourceDir — the folder the installer
// was copied FROM (CD-INSTALLER-RELOCATE-CANONICAL-DIR) — can be removed
// now that the permanent copy exists. It never removes anything without an
// explicit "yes"; declining or an unreadable answer just leaves sourceDir
// in place, which is always safe (it costs disk space, nothing else).
func maybeOfferRemoveSource(sourceDir string) {
	in := bufio.NewReader(os.Stdin)
	if !confirm(in, fmt.Sprintf(i18n.T(i18n.KeyRelocatePromptRemoveSourceTemplate), sourceDir)) {
		fmt.Print(i18n.T(i18n.KeyRelocateSourceKept))
		return
	}
	if err := os.RemoveAll(sourceDir); err != nil {
		fmt.Printf(i18n.T(i18n.KeyRelocateSourceRemoveErrTemplate), sourceDir, err)
		return
	}
	fmt.Printf(i18n.T(i18n.KeyRelocateSourceRemovedTemplate), sourceDir)
}
