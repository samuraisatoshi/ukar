package installer

import "testing"

func TestMaskCredentialsInEnvSnapshot_MasksDSNPassword(t *testing.T) {
	in := "UKAR_PG_DSN=postgres://ukar:s3cr3t@localhost:5432/ukar?sslmode=disable\nOLLAMA_URL=http://localhost:11434\n"

	got := maskCredentialsInEnvSnapshot(in)

	if contains(got, "s3cr3t") {
		t.Fatalf("password leaked into masked snapshot: %q", got)
	}
	if !contains(got, "postgres://ukar:***@localhost:5432/ukar") {
		t.Fatalf("expected masked DSN shape preserved, got %q", got)
	}
	if !contains(got, "OLLAMA_URL=http://localhost:11434") {
		t.Fatalf("non-credential line altered: %q", got)
	}
}

func TestHeadlessDiagnose_ErrorsWithoutClaudeCLIAvailable(t *testing.T) {
	// This only asserts the guard fires when the claude binary genuinely
	// isn't resolvable — it does not stub PATH, since HeadlessDiagnoseAvailable
	// just wraps exec.LookPath("claude") and this test only needs to exercise
	// the "unavailable" branch's error message when that's the case.
	if HeadlessDiagnoseAvailable() {
		t.Skip("claude CLI is on PATH in this environment — unavailable-branch not exercised here")
	}
	_, err := HeadlessDiagnose(nil, "some log")
	if err == nil {
		t.Fatalf("expected an error when claude CLI is unavailable")
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		func() bool {
			for i := 0; i+len(substr) <= len(s); i++ {
				if s[i:i+len(substr)] == substr {
					return true
				}
			}
			return false
		}())
}
