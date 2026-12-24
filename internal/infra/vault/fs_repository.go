// Package vault provides the filesystem implementation of domain/vault.VaultRepository.
package vault

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
)

// FilesystemVaultRepository implements vault.VaultRepository using the local filesystem.
// BasePath is the absolute root of the vault; all paths are resolved relative to it.
type FilesystemVaultRepository struct {
	basePath string
}

// NewFilesystemVaultRepository constructs the repository.
// basePath must be non-empty — fail-fast: VAULT_BASE_PATH is required.
func NewFilesystemVaultRepository(basePath string) (*FilesystemVaultRepository, error) {
	if basePath == "" {
		return nil, fmt.Errorf("VAULT_BASE_PATH must be set")
	}
	abs, err := filepath.Abs(basePath)
	if err != nil {
		return nil, fmt.Errorf("vault: invalid base path: %w", err)
	}
	return &FilesystemVaultRepository{basePath: abs}, nil
}

// compile-time assertion
var _ vault.VaultRepository = (*FilesystemVaultRepository)(nil)

// absPath resolves the relative doc path to a safe absolute path confined to the
// vault base via pathsafe.ConfineToGroup (CD-FSGRP-A4, single-base defense-in-depth
// complementing the domain-layer ".." check in domain/vault). Errors when rel
// escapes the base.
func (r *FilesystemVaultRepository) absPath(rel string) (string, error) {
	return fsconfine.Resolve([]string{r.basePath}, rel)
}

// ── Frontmatter helpers ───────────────────────────────────────────────

// ── VaultRepository implementation ────────────────────────────────────

func (r *FilesystemVaultRepository) ReadSection(cmd vault.ReadSectionCmd) (*vault.VaultSection, error) {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("vault: read document: %w", err)
	}
	doc := parseDocument(string(content))
	lines := strings.Split(doc.body, "\n")
	sections := parseSections(lines)
	sec := findSection(sections, cmd.HeadingPath)
	if sec == nil {
		return nil, fmt.Errorf("%w: section %q not found in %s", vault.ErrNotFound, cmd.HeadingPath, cmd.Path)
	}
	return &vault.VaultSection{
		Heading: sec.heading,
		Level:   sec.level,
		Content: sectionContent(sec),
	}, nil
}

func (r *FilesystemVaultRepository) WriteSection(cmd vault.WriteSectionCmd) (*vault.VaultSection, error) {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return nil, err
	}
	rawBytes, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("vault: read document: %w", err)
	}
	raw := string(rawBytes)
	doc := parseDocument(raw)
	lines := strings.Split(doc.body, "\n")
	sections := parseSections(lines)

	// Find the target section by simple heading match (single level).
	headingRE := regexp.MustCompile(`^(#{1,6})\s+(.+)$`)
	targetIdx := -1
	for i, s := range sections {
		if strings.EqualFold(s.heading, cmd.Heading) {
			targetIdx = i
			break
		}
	}

	newContent := "\n" + strings.TrimRight(cmd.Content, "\n") + "\n"
	if targetIdx < 0 {
		// Append new section at end.
		level := 2
		heading := strings.Repeat("#", level) + " " + cmd.Heading
		doc.body = strings.TrimRight(doc.body, "\n") + "\n\n" + heading + newContent
	} else {
		sec := sections[targetIdx]
		headingLine := lines[sec.start]
		m := headingRE.FindStringSubmatch(headingLine)
		level := len(m[1])
		prefix := strings.Repeat("#", level) + " " + sec.heading

		var replacement string
		if cmd.Mode == "append" {
			existing := sectionContent(&sec)
			replacement = prefix + "\n" + strings.TrimRight(existing, "\n") + newContent
		} else {
			replacement = prefix + newContent
		}
		newLines := make([]string, 0, len(lines)-(sec.end-sec.start)+1)
		newLines = append(newLines, lines[:sec.start]...)
		newLines = append(newLines, strings.Split(strings.TrimRight(replacement, "\n"), "\n")...)
		if sec.end < len(lines) {
			newLines = append(newLines, lines[sec.end:]...)
		}
		doc.body = strings.Join(newLines, "\n")
		// Re-parse for response
		lines = strings.Split(doc.body, "\n")
		sections = parseSections(lines)
		for _, s := range sections {
			if strings.EqualFold(s.heading, cmd.Heading) {
				sec = s
				break
			}
		}
		out, renderErr := renderDocument(doc.frontmatter, doc.body)
		if renderErr != nil {
			return nil, renderErr
		}
		if writeErr := os.WriteFile(abs, []byte(out), 0o644); writeErr != nil {
			return nil, fmt.Errorf("vault: write document: %w", writeErr)
		}
		return &vault.VaultSection{
			Heading: sec.heading,
			Level:   sec.level,
			Content: sectionContent(&sec),
		}, nil
	}

	out, renderErr := renderDocument(doc.frontmatter, doc.body)
	if renderErr != nil {
		return nil, renderErr
	}
	if writeErr := os.WriteFile(abs, []byte(out), 0o644); writeErr != nil {
		return nil, fmt.Errorf("vault: write document: %w", writeErr)
	}
	lines2 := strings.Split(doc.body, "\n")
	sections2 := parseSections(lines2)
	for _, s := range sections2 {
		if strings.EqualFold(s.heading, cmd.Heading) {
			return &vault.VaultSection{Heading: s.heading, Level: s.level, Content: sectionContent(&s)}, nil
		}
	}
	return &vault.VaultSection{Heading: cmd.Heading, Level: 2, Content: strings.TrimSpace(cmd.Content)}, nil
}

func (r *FilesystemVaultRepository) ReadFrontmatter(cmd vault.ReadFrontmatterCmd) (*vault.VaultFrontmatter, error) {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("vault: read document: %w", err)
	}
	doc := parseDocument(string(content))
	return &vault.VaultFrontmatter{Path: cmd.Path, Data: doc.frontmatter}, nil
}

func (r *FilesystemVaultRepository) WriteFrontmatter(cmd vault.WriteFrontmatterCmd) (*vault.VaultFrontmatter, error) {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("vault: read document: %w", err)
	}
	doc := parseDocument(string(content))
	for k, v := range cmd.Updates {
		doc.frontmatter[k] = v
	}
	out, renderErr := renderDocument(doc.frontmatter, doc.body)
	if renderErr != nil {
		return nil, renderErr
	}
	if writeErr := os.WriteFile(abs, []byte(out), 0o644); writeErr != nil {
		return nil, fmt.Errorf("vault: write document: %w", writeErr)
	}
	return &vault.VaultFrontmatter{Path: cmd.Path, Data: doc.frontmatter}, nil
}

func (r *FilesystemVaultRepository) CreateDocument(cmd vault.CreateDocumentCmd) (*vault.VaultDocument, error) {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return nil, fmt.Errorf("vault: create directories: %w", err)
	}

	var body string
	if cmd.Template != "" {
		tplAbs, err := r.absPath(cmd.Template)
		if err != nil {
			return nil, err
		}
		tplBytes, err := os.ReadFile(tplAbs)
		if err != nil {
			return nil, fmt.Errorf("vault: read template: %w", err)
		}
		body = string(tplBytes)
		for k, v := range cmd.TemplateVars {
			body = strings.ReplaceAll(body, "{{"+k+"}}", v)
		}
		// Strip frontmatter from template body; we'll re-apply merged fm.
		tplDoc := parseDocument(body)
		body = tplDoc.body
		// Merge template fm with cmd fm.
		if cmd.Frontmatter == nil {
			cmd.Frontmatter = tplDoc.frontmatter
		} else {
			for k, v := range tplDoc.frontmatter {
				if _, ok := cmd.Frontmatter[k]; !ok {
					cmd.Frontmatter[k] = v
				}
			}
		}
	} else {
		body = cmd.Body
	}

	out, err := renderDocument(cmd.Frontmatter, body)
	if err != nil {
		return nil, err
	}
	if writeErr := os.WriteFile(abs, []byte(out), 0o644); writeErr != nil {
		return nil, fmt.Errorf("vault: write document: %w", writeErr)
	}
	return documentSummary(cmd.Path, cmd.Frontmatter), nil
}

func documentSummary(path string, fm map[string]any) *vault.VaultDocument {
	title := ""
	if t, ok := fm["title"]; ok {
		title = fmt.Sprintf("%v", t)
	}
	if title == "" {
		base := filepath.Base(path)
		title = strings.TrimSuffix(base, filepath.Ext(base))
	}
	var tags []string
	if raw, ok := fm["tags"]; ok {
		switch v := raw.(type) {
		case []any:
			for _, t := range v {
				tags = append(tags, fmt.Sprintf("%v", t))
			}
		case []string:
			tags = v
		}
	}
	created := ""
	if c, ok := fm["created"]; ok {
		created = fmt.Sprintf("%v", c)
	}
	return &vault.VaultDocument{Path: path, Title: title, Tags: tags, Created: created}
}

func (r *FilesystemVaultRepository) ListDocuments(cmd vault.ListDocumentsCmd) ([]vault.VaultDocument, error) {
	root := r.basePath
	if cmd.Folder != "" {
		root = filepath.Join(r.basePath, cmd.Folder)
	}
	var docs []vault.VaultDocument
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		rel, _ := filepath.Rel(r.basePath, path)
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil // skip unreadable files
		}
		doc := parseDocument(string(content))
		docs = append(docs, *documentSummary(rel, doc.frontmatter))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("vault: list documents: %w", err)
	}
	return docs, nil
}

func (r *FilesystemVaultRepository) Search(cmd vault.SearchCmd) ([]vault.SearchResult, error) {
	root := r.basePath
	if cmd.Folder != "" {
		root = filepath.Join(r.basePath, cmd.Folder)
	}
	queryRE, err := regexp.Compile(cmd.Query)
	if err != nil {
		// Treat as plain text.
		queryRE = regexp.MustCompile(regexp.QuoteMeta(cmd.Query))
	}
	var results []vault.SearchResult
	walkErr := filepath.WalkDir(root, func(path string, d os.DirEntry, wErr error) error {
		if wErr != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		rel, _ := filepath.Rel(r.basePath, path)
		f, openErr := os.Open(path)
		if openErr != nil {
			return nil
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		lineNum := 0
		for scanner.Scan() {
			lineNum++
			line := scanner.Text()
			if queryRE.MatchString(line) {
				results = append(results, vault.SearchResult{
					Path:  rel,
					Line:  lineNum,
					Match: line,
				})
			}
		}
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("vault: search: %w", walkErr)
	}
	return results, nil
}

func (r *FilesystemVaultRepository) ReadTable(cmd vault.ReadTableCmd) (*vault.VaultTable, error) {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("vault: read document: %w", err)
	}
	doc := parseDocument(string(content))
	lines, err := r.scopeToSection(doc.body, cmd.Heading)
	if err != nil {
		return nil, err
	}
	tables := findTables(lines)
	idx := cmd.TableIndex
	if idx < 0 || idx >= len(tables) {
		// Post-review fix (2026-08-30): caller-supplied index is a client input
		// error, not a server failure — vault.ErrInvalidInput maps to 400 in
		// vaultErr, same class of fix as the section-not-found classification.
		return nil, &vault.ErrInvalidInput{Msg: fmt.Sprintf("vault: table index %d out of range (found %d)", idx, len(tables))}
	}
	tb := tables[idx]
	t := parseTable(lines[tb.startLine:tb.endLine])
	return &t, nil
}

func (r *FilesystemVaultRepository) AddTableRow(cmd vault.AddTableRowCmd) (*vault.VaultTable, error) {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return nil, err
	}
	rawBytes, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("vault: read document: %w", err)
	}
	doc := parseDocument(string(rawBytes))
	allLines := strings.Split(doc.body, "\n")
	scopedLines, err := r.scopeToSection(doc.body, cmd.Heading)
	if err != nil {
		return nil, err
	}
	tables := findTables(scopedLines)
	idx := cmd.TableIndex
	if idx < 0 || idx >= len(tables) {
		// Post-review fix (2026-08-30): caller-supplied index is a client input
		// error, not a server failure — vault.ErrInvalidInput maps to 400 in
		// vaultErr, same class of fix as the section-not-found classification.
		return nil, &vault.ErrInvalidInput{Msg: fmt.Sprintf("vault: table index %d out of range (found %d)", idx, len(tables))}
	}
	tb := tables[idx]
	t := parseTable(scopedLines[tb.startLine:tb.endLine])
	t.Rows = append(t.Rows, cmd.Values)

	// Find the absolute line offset for the scoped section.
	offset := r.sectionOffset(allLines, cmd.Heading)
	absEnd := offset + tb.endLine
	newRow := "| " + strings.Join(cmd.Values, " | ") + " |"
	newLines := make([]string, 0, len(allLines)+1)
	newLines = append(newLines, allLines[:absEnd]...)
	newLines = append(newLines, newRow)
	if absEnd < len(allLines) {
		newLines = append(newLines, allLines[absEnd:]...)
	}
	doc.body = strings.Join(newLines, "\n")
	out, renderErr := renderDocument(doc.frontmatter, doc.body)
	if renderErr != nil {
		return nil, renderErr
	}
	if writeErr := os.WriteFile(abs, []byte(out), 0o644); writeErr != nil {
		return nil, fmt.Errorf("vault: write document: %w", writeErr)
	}
	return &t, nil
}

func (r *FilesystemVaultRepository) UpdateTableRow(cmd vault.UpdateTableRowCmd) (*vault.VaultTable, error) {
	abs, err := r.absPath(cmd.Path)
	if err != nil {
		return nil, err
	}
	rawBytes, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("vault: read document: %w", err)
	}
	doc := parseDocument(string(rawBytes))
	allLines := strings.Split(doc.body, "\n")
	scopedLines, err := r.scopeToSection(doc.body, cmd.Heading)
	if err != nil {
		return nil, err
	}
	tables := findTables(scopedLines)
	idx := cmd.TableIndex
	if idx < 0 || idx >= len(tables) {
		// Post-review fix (2026-08-30): caller-supplied index is a client input
		// error, not a server failure — vault.ErrInvalidInput maps to 400 in
		// vaultErr, same class of fix as the section-not-found classification.
		return nil, &vault.ErrInvalidInput{Msg: fmt.Sprintf("vault: table index %d out of range (found %d)", idx, len(tables))}
	}
	tb := tables[idx]
	t := parseTable(scopedLines[tb.startLine:tb.endLine])

	colIdx := -1
	for i, h := range t.Headers {
		if strings.EqualFold(h, cmd.MatchColumn) {
			colIdx = i
			break
		}
	}
	if colIdx < 0 {
		// Post-review fix (2026-08-30): the caller-supplied matchColumn is a
		// client input error, not a server failure — 400 via ErrInvalidInput,
		// same class as the table-index-out-of-range fix above.
		return nil, &vault.ErrInvalidInput{Msg: fmt.Sprintf("vault: column %q not found", cmd.MatchColumn)}
	}

	updated := false
	for ri, row := range t.Rows {
		if colIdx < len(row) && row[colIdx] == cmd.MatchValue {
			for col, val := range cmd.Updates {
				for ci, h := range t.Headers {
					if strings.EqualFold(h, col) && ci < len(t.Rows[ri]) {
						t.Rows[ri][ci] = val
					}
				}
			}
			updated = true
			_ = ri
		}
	}
	if !updated {
		// Post-review fix (2026-08-30): a genuine "not found" condition — 404 via
		// vault.ErrNotFound, same pattern as scopeToSection's fix.
		return nil, fmt.Errorf("%w: no row with %s=%q found", vault.ErrNotFound, cmd.MatchColumn, cmd.MatchValue)
	}

	offset := r.sectionOffset(allLines, cmd.Heading)
	absStart := offset + tb.startLine
	absEnd := offset + tb.endLine
	rendered := renderTable(t)
	newLines := make([]string, 0, len(allLines))
	newLines = append(newLines, allLines[:absStart]...)
	newLines = append(newLines, rendered...)
	if absEnd < len(allLines) {
		newLines = append(newLines, allLines[absEnd:]...)
	}
	doc.body = strings.Join(newLines, "\n")
	out, renderErr := renderDocument(doc.frontmatter, doc.body)
	if renderErr != nil {
		return nil, renderErr
	}
	if writeErr := os.WriteFile(abs, []byte(out), 0o644); writeErr != nil {
		return nil, fmt.Errorf("vault: write document: %w", writeErr)
	}
	return &t, nil
}

// scopeToSection returns the lines of the named section (or the whole body if heading is "").
func (r *FilesystemVaultRepository) scopeToSection(body, heading string) ([]string, error) {
	lines := strings.Split(body, "\n")
	if heading == "" {
		return lines, nil
	}
	sections := parseSections(lines)
	for _, s := range sections {
		if strings.EqualFold(s.heading, heading) {
			return s.lines[1:], nil // skip the heading line itself
		}
	}
	// Post-review fix (2026-08-29): wrap with vault.ErrNotFound, same pattern as
	// ReadSection — an unwrapped fmt.Errorf here fell through vaultErr's generic
	// branch and became an opaque masked 500 "internal error" for what is really
	// just "heading text didn't match" (most common trigger: the file's heading
	// carries an Obsidian {#anchor} that the caller omitted).
	return nil, fmt.Errorf("%w: section %q not found", vault.ErrNotFound, heading)
}

// sectionOffset returns the 0-based line index of the first content line after heading.
func (r *FilesystemVaultRepository) sectionOffset(allLines []string, heading string) int {
	if heading == "" {
		return 0
	}
	sections := parseSections(allLines)
	for _, s := range sections {
		if strings.EqualFold(s.heading, heading) {
			return s.start + 1 // content starts after heading line
		}
	}
	return 0
}
