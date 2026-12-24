package usermodel

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/samuraisatoshi/ukar/internal/domain/usermodel"
)

// claudeMemoryHostID tags every Observation produced by ImportClaudeMemory —
// it always comes from the Claude Code local memory system, never from a
// caller-supplied value.
const claudeMemoryHostID = "claude-code"

// claudeMemoryEvidencePrefix precedes the source file's absolute path in
// Evidence. ImportClaudeMemory uses this exact string as the idempotency key:
// a second run over the same directory finds an active Observation whose
// Evidence starts with this prefix + the same path and skips it, so
// re-importing never duplicates.
const claudeMemoryEvidencePrefix = "migrated from Claude Code local memory: "

// maxClaimRunes bounds how much of a memory file's body becomes the Claim —
// short files are copied verbatim, longer ones are cut at the nearest
// preceding whitespace with a trailing ellipsis.
const maxClaimRunes = 400

// ImportClaudeMemoryResult reports what one ImportClaudeMemory run did.
type ImportClaudeMemoryResult struct {
	// Imported holds the frontmatter `name` (== Topic) of every file newly
	// persisted as an Observation this run.
	Imported []string `json:"imported"`
	// Skipped holds every file this run did not import, with why.
	Skipped []SkippedMemoryFile `json:"skipped"`
}

// SkippedMemoryFile explains why one memory file was not imported.
type SkippedMemoryFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// memoryTypeToObservationType maps a Claude Code local-memory frontmatter
// `metadata.type` to a usermodel.ObservationType. There is no 1:1 vocabulary
// between the two systems, so this is a deliberate, documented projection
// onto the 4 buckets Observation supports:
//
//   - "user"      -> preference   (a personal, cross-project preference)
//   - "feedback"  -> correction   (a correction of past agent behavior)
//   - "project"   -> confirmation (a decided/confirmed project-specific fact)
//   - "reference" -> expertise    (stable reference/domain knowledge)
func memoryTypeToObservationType(t string) (usermodel.ObservationType, bool) {
	switch t {
	case "user":
		return usermodel.ObservationPreference, true
	case "feedback":
		return usermodel.ObservationCorrection, true
	case "project":
		return usermodel.ObservationConfirmation, true
	case "reference":
		return usermodel.ObservationExpertise, true
	default:
		return "", false
	}
}

// ClaudeMemoryDir returns the directory Claude Code itself reads local
// memory notes from for the project at projectDir: ~/.claude/projects/
// <sanitized-projectDir>/memory. Sanitization mirrors Claude Code's own
// convention of turning every path separator into a literal "-" (e.g.
// "/Users/me/repo" -> "-Users-me-repo").
func ClaudeMemoryDir(claudeHome, projectDir string) string {
	sanitized := strings.ReplaceAll(projectDir, string(filepath.Separator), "-")
	return filepath.Join(claudeHome, "projects", sanitized, "memory")
}

type claudeMemoryFrontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Metadata    struct {
		Type string `yaml:"type"`
	} `yaml:"metadata"`
}

// parseClaudeMemoryFile splits a Claude Code memory .md file into its
// leading "---"-delimited YAML frontmatter and its Markdown body.
func parseClaudeMemoryFile(raw []byte) (claudeMemoryFrontmatter, string, error) {
	lines := strings.Split(string(raw), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return claudeMemoryFrontmatter{}, "", fmt.Errorf("missing leading frontmatter delimiter")
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return claudeMemoryFrontmatter{}, "", fmt.Errorf("unterminated frontmatter block")
	}

	var fm claudeMemoryFrontmatter
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:end], "\n")), &fm); err != nil {
		return claudeMemoryFrontmatter{}, "", fmt.Errorf("parse frontmatter: %w", err)
	}
	body := strings.TrimSpace(strings.Join(lines[end+1:], "\n"))
	return fm, body, nil
}

// summarizeClaim returns body verbatim when short, otherwise the first
// maxClaimRunes runes cut at the nearest preceding whitespace plus "…".
func summarizeClaim(body string) string {
	runes := []rune(body)
	if len(runes) <= maxClaimRunes {
		return body
	}
	cut := maxClaimRunes
	for cut > 0 && !unicode.IsSpace(runes[cut]) {
		cut--
	}
	if cut == 0 {
		cut = maxClaimRunes
	}
	return strings.TrimSpace(string(runes[:cut])) + "…"
}

// ImportClaudeMemory is a one-shot, read-only, one-way bridge: it reads every
// *.md file in ClaudeMemoryDir(claudeHome, projectDir) and turns each into
// exactly one Observation via Observe (HostID=claudeMemoryHostID,
// Confidence=1.0 since these notes are human-curated). It never writes to,
// renames, or deletes any file under that directory, and it never changes
// Claude Code's own native memory loading — this is purely an additive,
// host-neutral copy into the usermodel store.
//
// Frontmatter `metadata.type == "user"` is treated as cross-project/global
// regardless of the workspaceID the caller passed (WorkspaceID is forced to
// "" for those), since "user" explicitly means the fact is not tied to one
// project. Every other type is attached to workspaceID as given by the
// caller (which may itself be "" if the caller wants everything global).
//
// Idempotent by construction: a file is identified by an Evidence string
// that embeds its absolute path (claudeMemoryEvidencePrefix + path). Before
// creating an Observation for a file, ImportClaudeMemory lists the active
// Observations already on that (workspace, topic) partition and skips the
// file if one of them already carries that exact Evidence — so re-running
// the import over an unchanged directory imports nothing new.
func (s *UserModelService) ImportClaudeMemory(ctx context.Context, workspaceID, claudeHome, projectDir string) (ImportClaudeMemoryResult, error) {
	dir := ClaudeMemoryDir(claudeHome, projectDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ImportClaudeMemoryResult{}, fmt.Errorf("usermodel: read claude memory dir %s: %w", dir, err)
	}

	var paths []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		paths = append(paths, filepath.Join(dir, e.Name()))
	}
	sort.Strings(paths) // deterministic run order

	var result ImportClaudeMemoryResult
	for _, path := range paths {
		if err := s.importOneMemoryFile(ctx, workspaceID, path, &result); err != nil {
			return result, err
		}
	}
	return result, nil
}

func (s *UserModelService) importOneMemoryFile(ctx context.Context, workspaceID, path string, result *ImportClaudeMemoryResult) error {
	skip := func(reason string) {
		result.Skipped = append(result.Skipped, SkippedMemoryFile{Path: path, Reason: reason})
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		skip(err.Error())
		return nil
	}
	fm, body, err := parseClaudeMemoryFile(raw)
	if err != nil {
		skip(err.Error())
		return nil
	}
	if fm.Name == "" {
		skip("missing frontmatter name")
		return nil
	}
	obsType, ok := memoryTypeToObservationType(fm.Metadata.Type)
	if !ok {
		skip(fmt.Sprintf("unknown metadata.type %q", fm.Metadata.Type))
		return nil
	}

	ws := workspaceID
	if fm.Metadata.Type == "user" {
		ws = "" // cross-project/global regardless of the caller's workspace
	}

	claim := summarizeClaim(body)
	if claim == "" {
		claim = fm.Description
	}
	if claim == "" {
		skip("empty body and description")
		return nil
	}

	evidence := claudeMemoryEvidencePrefix + path
	active, err := s.store.ListActive(ctx, ws, fm.Name)
	if err != nil {
		return fmt.Errorf("usermodel: list active for topic %q: %w", fm.Name, err)
	}
	for _, o := range active {
		if o.Evidence == evidence {
			skip("already imported")
			return nil
		}
	}

	if _, err := s.Observe(ctx, claudeMemoryHostID, ws, fm.Name, obsType, claim, evidence, 1.0); err != nil {
		return fmt.Errorf("usermodel: observe %q: %w", fm.Name, err)
	}
	result.Imported = append(result.Imported, fm.Name)
	return nil
}
