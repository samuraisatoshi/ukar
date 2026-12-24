package memoryindex

import "testing"

func TestProjectSlug(t *testing.T) {
	for root, want := range map[string]string{
		"/Users/alice/Documents/DevLabs/typescript/ukar": "-Users-alice-Documents-DevLabs-typescript-ukar",
		"/Users/alice/my.project v2":                                         "-Users-alice-my-project-v2",
		"/tmp/caf\u00e9":                                                    "-tmp-caf-",
		"/tmp/a\U0001F600b":                                                 "-tmp-a--b",
		"C:/Users/me/app":                                                   "C--Users-me-app",
		"":                                                                  "",
		"abc123":                                                            "abc123",
	} {
		if got := ProjectSlug(root); got != want {
			t.Errorf("ProjectSlug(%q) = %q, want %q", root, got, want)
		}
	}
}

func TestFolderNamesAreTheOnesOfClaudeCode(t *testing.T) {
	if MemoryDirName != "memory" || ArchiveDirName != "memory-archive" {
		t.Fatalf("names = %q and %q", MemoryDirName, ArchiveDirName)
	}
}
