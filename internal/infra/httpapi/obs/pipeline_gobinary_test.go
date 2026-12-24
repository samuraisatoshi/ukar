package obshttp

import "testing"

func TestValidStack(t *testing.T) {
	for _, s := range availableStacks {
		if !validStack(s) {
			t.Errorf("validStack(%q) = false, want true", s)
		}
	}
	if validStack("unknown-stack") {
		t.Error("validStack(unknown-stack) = true, want false")
	}
	if validStack("") {
		t.Error("validStack(empty) = true, want false")
	}
}

func TestScaffoldFilesGoBinary(t *testing.T) {
	files := scaffoldFilesForStack("myapp", "go-binary")
	if len(files) != 3 {
		t.Fatalf("scaffoldFilesForStack(go-binary) returned %d files, want 3", len(files))
	}

	names := map[string]bool{}
	for _, f := range files {
		names[f.Name] = true
		if f.Content == "" {
			t.Errorf("file %q has empty content", f.Name)
		}
	}

	for _, want := range []string{"azure-pipelines.yml", "build.sh", "Makefile"} {
		if !names[want] {
			t.Errorf("missing scaffold file %q", want)
		}
	}
}

func TestScaffoldFilesGoBinaryContainsName(t *testing.T) {
	files := scaffoldFilesForStack("my-service", "go-binary")
	for _, f := range files {
		if !containsStr(f.Content, "my-service") {
			t.Errorf("scaffold file %q does not contain project name 'my-service'", f.Name)
		}
	}
}

func TestScaffoldFilesGoBinaryNoRegression(t *testing.T) {
	ts := scaffoldFilesForStack("app", "typescript-app")
	if len(ts) != 3 {
		t.Errorf("typescript-app scaffold: got %d files, want 3", len(ts))
	}
}

func containsStr(s, sub string) bool {
	for i := range s {
		if i+len(sub) <= len(s) && s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
