package installer

import "runtime"

type StepStatus int

const (
	StatusPending StepStatus = iota
	StatusRunning
	StatusDone
	StatusFailed
	StatusSkipped
)

type StepResult struct {
	Detail string
	Err    error
}

type Config struct {
	UKARDir      string
	WorkspaceID string
	Version     string
	CLITarget   string // claude | opencode | both
	// OllamaCloudAPIKey, when set, means the low-resource-host advisory
	// (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY) was accepted with the "use
	// Ollama Cloud" choice: the key is written to <UKARDir>/ollama.cloud and
	// OLLAMA_REASONING_MODEL is pinned to the "-cloud" model instead of the
	// local one. Mutually exclusive with SkipLocalOllama in practice (the
	// advisory only ever sets one), but both false/empty is the normal,
	// non-degraded-host path and behaves exactly as before this card.
	OllamaCloudAPIKey string
	// SkipLocalOllama, when true, means the low-resource-host advisory was
	// accepted with the "skip local Ollama" choice: OLLAMA_URL is never
	// written to ~/.ukar/env, and the Ollama/models dependencies are dropped
	// from the install plan entirely. Every call site that otherwise assumes
	// Ollama falls back to the claude-cli headless backend when OLLAMA_URL is
	// absent (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY part 2).
	SkipLocalOllama bool
	// AIProvider selects the configured inference backend (ollama, magnitude,
	// antigravity, grok-build, grok-bot, opencode-cli, opencode-api, ollama-cloud,
	// gemini-api, claude-cli). Empty / "auto" preserves auto-detection.
	AIProvider string
	// AIAPIKey holds an API key entered interactively during setup; written only
	// to ~/.ukar/env (mode 0600), NEVER to ai-providers.yaml.
	AIAPIKey string
	// AIModel optionally overrides the provider's default model in ~/.ukar/ai-providers.yaml.
	AIModel string
	// RoleOverrides holds repeatable --role <role>=<provider>:<model>[,think=false][,num_ctx=N]
	// specs allowing heterogeneous per-task provider/model routing at install time.
	RoleOverrides []string
	// DBProvider selects the PostgreSQL backend (local, neon, supabase, aiven, railway, custom).
	DBProvider string
	// RemotePGDSN holds an explicit remote DSN sourced from env; written only to ~/.ukar/env (0600).
	RemotePGDSN string
	// RemotePGDirectDSN holds an optional direct/session DSN for migrations over poolers.
	RemotePGDirectDSN string
	// IndexPGDSN holds an optional local index-plane DSN for Split DB mode.
	IndexPGDSN string
	// SkipLocalPostgres skips OS PostgreSQL/pgvector installation when using a remote BYO DB.
	SkipLocalPostgres bool
}

type OS int

const (
	OSMacOS OS = iota
	OSLinux
	OSWindows
	OSUnknown
)

func DetectOS() OS {
	switch runtime.GOOS {
	case "darwin":
		return OSMacOS
	case "linux":
		return OSLinux
	case "windows":
		return OSWindows
	default:
		return OSUnknown
	}
}

func (o OS) String() string {
	switch o {
	case OSMacOS:
		return "macOS"
	case OSLinux:
		return "Linux"
	case OSWindows:
		return "Windows"
	default:
		return "Unknown"
	}
}

type PkgManager int

const (
	PkgBrew PkgManager = iota
	PkgApt
	PkgDnf
	PkgPacman
	PkgWinget
	PkgChoco
	PkgNone
)

func (p PkgManager) String() string {
	switch p {
	case PkgBrew:
		return "brew"
	case PkgApt:
		return "apt-get"
	case PkgDnf:
		return "dnf"
	case PkgPacman:
		return "pacman"
	case PkgWinget:
		return "winget"
	case PkgChoco:
		return "choco"
	default:
		return "none"
	}
}

type PrereqItem struct {
	Name      string
	Available bool
	Version   string
	Hint      string
}

type PrereqSummary struct {
	Items   []PrereqItem
	AllGood bool
}

// DepKey identifies an installable dependency or optional install action.
type DepKey string

const (
	DepGit         DepKey = "git"
	DepPostgres    DepKey = "postgres"
	DepOllama      DepKey = "ollama"
	DepModels      DepKey = "models"
	DepNode        DepKey = "node"
	DepClaudeCLI   DepKey = "claude-cli"
	DepOpencodeCLI DepKey = "opencode-cli"
	DepJq          DepKey = "jq"
	DepTLCRS       DepKey = "tlc-rs"
	DepService     DepKey = "service"
)

// Dependency is one wizard line item: detected state + how to install it.
// Install receives a Runner so installs are testable without touching the host.
type Dependency struct {
	Key       DepKey
	Name      string
	Detail    string
	Installed bool
	Version   string
	Selected  bool
	Install   func(r Runner) (string, error)
}

// Runner abstracts command execution for installers (test seam).
type Runner interface {
	Run(name string, args ...string) (string, error)
	LookPath(name string) bool
}
