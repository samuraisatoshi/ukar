package main

// versionRequested reports whether the CLI args ask for the version to be
// printed (`ukar-core --version` / `-version` / `-v`). It is a pure helper so the
// behaviour is unit-testable without running main().
func versionRequested(args []string) bool {
	for _, a := range args {
		switch a {
		case "--version", "-version", "-v":
			return true
		}
	}
	return false
}
