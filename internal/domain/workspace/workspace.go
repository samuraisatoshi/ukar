package workspace

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ── Value Objects ─────────────────────────────────────────────────────────────

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// WorkspaceID is a validated string identity for a Workspace.
type WorkspaceID struct{ value string }

func NewWorkspaceID(s string) (WorkspaceID, error) {
	if s == "" || len(s) > 64 {
		return WorkspaceID{}, errors.New("workspace id must be 1..64 chars")
	}
	if !idPattern.MatchString(s) {
		return WorkspaceID{}, errors.New("workspace id must be alphanumeric, dash or underscore")
	}
	return WorkspaceID{value: s}, nil
}

func MustWorkspaceID(s string) WorkspaceID {
	id, err := NewWorkspaceID(s)
	if err != nil {
		panic(err)
	}
	return id
}

func (w WorkspaceID) String() string { return w.value }

// MarshalJSON serialises WorkspaceID as a plain JSON string.
func (w WorkspaceID) MarshalJSON() ([]byte, error) { return json.Marshal(w.value) }

// UnmarshalJSON parses a plain JSON string into WorkspaceID.
func (w *WorkspaceID) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == "" {
		*w = WorkspaceID{}
		return nil
	}
	parsed, err := NewWorkspaceID(s)
	if err != nil {
		return err
	}
	*w = parsed
	return nil
}

// ── Enumerations ──────────────────────────────────────────────────────────────

type WorkspaceStatus string

const (
	StatusActive   WorkspaceStatus = "active"
	StatusArchived WorkspaceStatus = "archived"
	StatusTemplate WorkspaceStatus = "template"
)

func (s WorkspaceStatus) Valid() bool {
	return s == StatusActive || s == StatusArchived || s == StatusTemplate
}

type DeployTarget string

const (
	DeployGCPCloudRun    DeployTarget = "gcp-cloud-run"
	DeployAWSECS         DeployTarget = "aws-ecs"
	DeployDockerRegistry DeployTarget = "docker-registry"
	DeployNone           DeployTarget = "none"
)

type RepoType string

const (
	RepoMainMonoRepo          RepoType = "MAIN-MONO-REPO"
	RepoModuleIndependentRepo RepoType = "MODULE-INDEPENDENT-REPO"
	RepoOther                 RepoType = "other"
)

type CloudProvider string

const (
	ProviderGCP   CloudProvider = "gcp"
	ProviderAWS   CloudProvider = "aws"
	ProviderAzure CloudProvider = "azure"
	ProviderOther CloudProvider = "other"
)

func (p CloudProvider) Valid() bool {
	return p == ProviderGCP || p == ProviderAWS || p == ProviderAzure || p == ProviderOther
}

// WorkspaceType classifies a workspace within a project hierarchy.
type WorkspaceType string

const (
	TypeStandalone   WorkspaceType = "standalone"
	TypeOrchestrator WorkspaceType = "orchestrator"
	TypeComponent    WorkspaceType = "component"
)

func (t WorkspaceType) Valid() bool {
	return t == TypeStandalone || t == TypeOrchestrator || t == TypeComponent
}

// ── Cloud Project Entry ───────────────────────────────────────────────────────

type CloudProjectEntry struct {
	ID        string
	Provider  CloudProvider
	Env       string
	IsDefault bool
}

// ExternalPathEntry is a filesystem path outside the workspace's own directory
// group that the user has explicitly approved as an additional pathsafe.ConfineToGroup
// root (CD-WORKSPACE-EXTERNAL-PATH-REGISTRY) — e.g. /tmp, where system_bash/
// pty_session-* redirect large command output for file_* tools to read back
// without the agent falling through to an unscoped native Read.
type ExternalPathEntry struct {
	Path       string
	Reason     string
	ApprovedAt time.Time
}

// ── Workspace Aggregate ───────────────────────────────────────────────────────

type Workspace struct {
	ID          WorkspaceID
	Name        string
	Directory   string // broad prefix for workspace.info discovery (FindByDirectoryPrefix); may be a parent folder containing sibling git checkouts
	GitRoot     string // exact git checkout used by worktree/dispatch git operations — see worktreeinfra.ResolveRepoRoot (CD-WORKSPACE-GITROOT-FIELD)
	VaultRel    string // vault path relative to Directory; empty = legacy default "obsidian-vault" (CD-WORKSPACE-VAULTREL-FIELD), orthogonal to GitRoot
	Description string

	Status            WorkspaceStatus
	PrimaryLanguage   string
	TechStack         []string
	DeployTarget      DeployTarget
	RepoType          RepoType
	Metadata          map[string]interface{}
	ContractsAuth     []string
	ActiveEnv         string
	TokenBalanceUSD   float64
	CloudProjects     []CloudProjectEntry
	ExternalPaths     []ExternalPathEntry
	Envs              map[string]string
	ParentWorkspaceID string // empty = root workspace
	WorkspaceType     WorkspaceType
	ADOOrg            string
	ADOProject        string
	ADORepoID         string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// NewWorkspace creates a new workspace with defaults.
func NewWorkspace(id, name, dir string) (*Workspace, error) {
	wid, err := NewWorkspaceID(id)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, errors.New("workspace name must not be empty")
	}
	if dir == "" {
		return nil, errors.New("workspace directory must not be empty")
	}
	now := time.Now().UTC()
	return &Workspace{
		ID:            wid,
		Name:          name,
		Directory:     dir,
		Status:        StatusActive,
		WorkspaceType: TypeStandalone,

		Metadata:      make(map[string]interface{}),
		Envs:          make(map[string]string),
		TechStack:     []string{},
		ContractsAuth: []string{},
		CloudProjects: []CloudProjectEntry{},
		ExternalPaths: []ExternalPathEntry{},
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

// ReconstituteWorkspace rebuilds a Workspace from persisted data without validation.
func ReconstituteWorkspace(w Workspace) *Workspace {
	if w.Metadata == nil {
		w.Metadata = make(map[string]interface{})
	}
	if w.Envs == nil {
		w.Envs = make(map[string]string)
	}
	if w.TechStack == nil {
		w.TechStack = []string{}
	}
	if w.ContractsAuth == nil {
		w.ContractsAuth = []string{}
	}
	if w.CloudProjects == nil {
		w.CloudProjects = []CloudProjectEntry{}
	}
	if w.ExternalPaths == nil {
		w.ExternalPaths = []ExternalPathEntry{}
	}
	return &w
}

func (w *Workspace) touch() { w.UpdatedAt = time.Now().UTC() }

// Update applies optional field updates, ignoring zero-value fields.
func (w *Workspace) Update(name, description, primaryLanguage string, techStack []string, deployTarget DeployTarget, repoType RepoType) {
	changed := false
	if name != "" {
		w.Name = name
		changed = true
	}
	if description != "" {
		w.Description = description
		changed = true
	}
	if primaryLanguage != "" {
		w.PrimaryLanguage = primaryLanguage
		changed = true
	}
	if techStack != nil {
		w.TechStack = techStack
		changed = true
	}
	if deployTarget != "" {
		w.DeployTarget = deployTarget
		changed = true
	}
	if repoType != "" {
		w.RepoType = repoType
		changed = true
	}
	if changed {
		w.touch()
	}
}

// SetEnv sets an environment variable on the workspace.
func (w *Workspace) SetEnv(key, val string) error {
	if key == "" {
		return errors.New("env key must not be empty")
	}
	if w.Envs == nil {
		w.Envs = make(map[string]string)
	}
	w.Envs[key] = val
	w.touch()
	return nil
}

// UnsetEnv removes an environment variable from the workspace.
func (w *Workspace) UnsetEnv(key string) {
	delete(w.Envs, key)
	w.touch()
}

// UpsertCloudProject adds or updates a cloud project entry identified by (ID, Env).
// If IsDefault is true, all other entries are demoted.
func (w *Workspace) UpsertCloudProject(entry CloudProjectEntry) error {
	if entry.ID == "" || len(entry.ID) > 255 {
		return errors.New("cloud project id must be 1..255 chars")
	}
	if entry.Env == "" || len(entry.Env) > 64 {
		return errors.New("cloud project env must be 1..64 chars")
	}
	if !entry.Provider.Valid() {
		return errors.New("invalid cloud provider")
	}
	idx := -1
	for i, e := range w.CloudProjects {
		if e.ID == entry.ID && e.Env == entry.Env {
			idx = i
			break
		}
	}
	if idx >= 0 {
		w.CloudProjects[idx] = entry
	} else {
		w.CloudProjects = append(w.CloudProjects, entry)
	}
	if entry.IsDefault {
		for i := range w.CloudProjects {
			if w.CloudProjects[i].ID != entry.ID || w.CloudProjects[i].Env != entry.Env {
				w.CloudProjects[i].IsDefault = false
			}
		}
	}
	w.touch()
	return nil
}

// RemoveCloudProject removes a cloud project by (id, env). Returns false if not found.
func (w *Workspace) RemoveCloudProject(id, env string) bool {
	before := len(w.CloudProjects)
	next := w.CloudProjects[:0]
	for _, e := range w.CloudProjects {
		if e.ID != id || e.Env != env {
			next = append(next, e)
		}
	}
	w.CloudProjects = next
	if len(w.CloudProjects) < before {
		if w.ActiveEnv != "" {
			found := false
			for _, e := range w.CloudProjects {
				if e.Env == w.ActiveEnv {
					found = true
					break
				}
			}
			if !found {
				w.ActiveEnv = ""
			}
		}
		w.touch()
		return true
	}
	return false
}

// AddExternalPath registers an absolute filesystem path outside the workspace
// group as an additional pathsafe.ConfineToGroup root (CD-WORKSPACE-EXTERNAL-PATH-REGISTRY).
// Re-adding an existing path updates its reason/timestamp instead of duplicating it.
// This never relaxes confinement for anyone who hasn't explicitly registered a
// path — it only ever adds roots, never removes the workspace group's own.
func (w *Workspace) AddExternalPath(path, reason string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("external path must not be empty")
	}
	if !filepath.IsAbs(path) {
		return errors.New("external path must be absolute")
	}
	clean := filepath.Clean(path)
	entry := ExternalPathEntry{Path: clean, Reason: reason, ApprovedAt: time.Now().UTC()}
	for i, e := range w.ExternalPaths {
		if e.Path == clean {
			w.ExternalPaths[i] = entry
			w.touch()
			return nil
		}
	}
	w.ExternalPaths = append(w.ExternalPaths, entry)
	w.touch()
	return nil
}

// RemoveExternalPath revokes a previously-registered external path. Returns
// false if the path was not registered.
func (w *Workspace) RemoveExternalPath(path string) bool {
	clean := filepath.Clean(path)
	before := len(w.ExternalPaths)
	next := w.ExternalPaths[:0]
	for _, e := range w.ExternalPaths {
		if e.Path != clean {
			next = append(next, e)
		}
	}
	w.ExternalPaths = next
	if len(w.ExternalPaths) < before {
		w.touch()
		return true
	}
	return false
}

// SetActiveEnv binds the workspace to an env that must exist in CloudProjects.
func (w *Workspace) SetActiveEnv(env string) error {
	for _, e := range w.CloudProjects {
		if e.Env == env {
			w.ActiveEnv = env
			w.touch()
			return nil
		}
	}
	return errors.New("env not found in cloud projects")
}

// Archive transitions the workspace to archived status.
func (w *Workspace) Archive() error {
	if w.Status == StatusArchived {
		return errors.New("workspace is already archived")
	}
	w.Status = StatusArchived
	w.touch()
	return nil
}

// Activate transitions the workspace to active status.
func (w *Workspace) Activate() error {
	if w.Status == StatusActive {
		return errors.New("workspace is already active")
	}
	w.Status = StatusActive
	w.touch()
	return nil
}

// ValidateGitConfig validates workspace git configuration.
// A component workspace requires a non-empty ParentWorkspaceID.
func (w *Workspace) ValidateGitConfig() error {
	if w.WorkspaceType == TypeComponent && w.ParentWorkspaceID == "" {
		return ErrComponentRequiresParent
	}
	return nil
}

// SetADOCoords updates the Azure DevOps repository coordinates.
func (w *Workspace) SetADOCoords(org, project, repoID string) {
	w.ADOOrg = org
	w.ADOProject = project
	w.ADORepoID = repoID
	w.touch()
}

// SetParent sets the orchestrator this workspace belongs to. Existence and
// type of parentID are the caller's responsibility (the aggregate has no
// repository access) — see WorkspaceService.SetGitCoords.
func (w *Workspace) SetParent(parentID string) {
	w.ParentWorkspaceID = parentID
	w.touch()
}
