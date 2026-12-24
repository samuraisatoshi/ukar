package ollama

import "testing"

func TestBaseURLIsTheOllamaUrlOfTheEnvironmentOrTheLocalDefault(t *testing.T) {
	t.Setenv("OLLAMA_URL", "http://127.0.0.1:9999")
	if got := NewClient().BaseURL(); got != "http://127.0.0.1:9999" {
		t.Fatalf("BaseURL = %q, want the value of OLLAMA_URL", got)
	}
	t.Setenv("OLLAMA_URL", "")
	if got := NewClient().BaseURL(); got != "http://localhost:11434" {
		t.Fatalf("BaseURL = %q, want the localhost default", got)
	}
}
