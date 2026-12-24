package pty

// Mode controls whether to run a shell command or a claude-code prompt.
type Mode string

const (
	ModeShell      Mode = "shell"
	ModeClaudeCode Mode = "claude-code"
)

// WorkspaceBashInput is the DTO for workspace-bash execution requests.
type WorkspaceBashInput struct {
	Mode    Mode
	Command *string
	Prompt  *string
	Env     *string
	Workdir *string
	// TimeoutMs defaults to 300_000 when zero.
	TimeoutMs      int64
	AutoConfirm    bool
	StreamToBroker bool
	// Analyze triggers llama3.2 summarisation when the output file is <= 8 KB.
	// For larger outputs a truncation note is returned without calling Ollama.
	Analyze bool
	AgentID *string
	// Populated by use case after cloud project resolution — not from callers.
	ProjectID  *string
	ConfigName *string
}
