package terraform

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/terraform"
)

// HCLRepository implements domain.TerraformRepository using line-based
// string parsing. No external HCL library or subprocess execution.
type HCLRepository struct{}

// NewHCLRepository constructs an HCLRepository.
func NewHCLRepository() *HCLRepository { return &HCLRepository{} }

// ── domain.TerraformRepository ─────────────────────────────────────────────────

func (r *HCLRepository) List(_ context.Context, path string) ([]domain.TerraformBlock, error) {
	if err := validatePath(path); err != nil {
		return nil, err
	}
	content, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return parseTfBlocks(content), nil
}

func (r *HCLRepository) Get(_ context.Context, path string, ref domain.BlockRef) (string, error) {
	if err := validatePath(path); err != nil {
		return "", err
	}
	content, err := readFile(path)
	if err != nil {
		return "", err
	}
	blocks := parseTfBlocks(content)
	block := findBlock(blocks, ref.BlockType, ref.Labels)
	if block == nil {
		return "", domain.ErrBlockNotFound
	}
	if ref.AttrKey == "" {
		lines := []string{}
		for _, l := range strings.Split(block.Content, "\n") {
			t := strings.TrimSpace(l)
			if t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "//") && t != "}" {
				lines = append(lines, t)
			}
		}
		return strings.Join(lines, "\n"), nil
	}
	val := getBlockAttribute(block.Content, ref.AttrKey)
	if val == "" {
		return "", domain.ErrAttrNotFound
	}
	return val, nil
}

func (r *HCLRepository) Set(_ context.Context, path string, ref domain.BlockRef, newValue string) error {
	if err := validatePath(path); err != nil {
		return err
	}
	content, err := readFile(path)
	if err != nil {
		return err
	}
	blocks := parseTfBlocks(content)
	block := findBlock(blocks, ref.BlockType, ref.Labels)
	if block == nil {
		return domain.ErrBlockNotFound
	}
	newContent := setBlockAttribute(block.Content, ref.AttrKey, newValue)
	if newContent == "" {
		return domain.ErrAttrNotFound
	}
	updated := replaceBlockContent(content, block, newContent)
	return os.WriteFile(path, []byte(updated), 0644)
}

func (r *HCLRepository) AddResource(_ context.Context, path string, blockType string, labels []string, attributes map[string]string) error {
	if err := validatePath(path); err != nil {
		return err
	}
	existing := ""
	if data, err := os.ReadFile(path); err == nil {
		existing = string(data)
	}
	labelStr := ""
	if len(labels) > 0 {
		quoted := make([]string, len(labels))
		for i, l := range labels {
			quoted[i] = fmt.Sprintf("%q", l)
		}
		labelStr = " " + strings.Join(quoted, " ")
	}
	attrLines := make([]string, 0, len(attributes))
	for k, v := range attributes {
		attrLines = append(attrLines, fmt.Sprintf("  %s = %s", k, v))
	}
	block := fmt.Sprintf("\n%s%s {\n%s\n}\n", blockType, labelStr, strings.Join(attrLines, "\n"))
	trailing := ""
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		trailing = "\n"
	}
	return os.WriteFile(path, []byte(existing+trailing+block), 0644)
}

func (r *HCLRepository) Validate(_ context.Context, path string) ([]domain.ValidationError, error) {
	if err := validatePath(path); err != nil {
		return nil, err
	}
	content, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return validateHCL(content), nil
}

func (r *HCLRepository) VarsGet(_ context.Context, path string, key string) ([]domain.TfVar, error) {
	if err := validatePath(path); err != nil {
		return nil, err
	}
	content, err := readFile(path)
	if err != nil {
		return nil, err
	}
	vars := parseTfvars(content)
	if key == "" {
		return vars, nil
	}
	for _, v := range vars {
		if v.Key == key {
			return []domain.TfVar{v}, nil
		}
	}
	return nil, domain.ErrVarNotFound
}

func (r *HCLRepository) VarsSet(_ context.Context, path string, key string, value string) error {
	if err := validatePath(path); err != nil {
		return err
	}
	existing := ""
	if data, err := os.ReadFile(path); err == nil {
		existing = string(data)
	}
	updated := setTfvar(existing, key, value)
	return os.WriteFile(path, []byte(updated), 0644)
}

// ── Path guard ────────────────────────────────────────────────────────────────

func validatePath(path string) error {
	if strings.Contains(path, "..") {
		return domain.ErrPathTraversal
	}
	if !strings.HasSuffix(path, ".tf") && !strings.HasSuffix(path, ".tfvars") {
		return domain.ErrInvalidFileType
	}
	return nil
}

func readFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("terraform: cannot read %s: %w", path, err)
	}
	return string(data), nil
}

// ── HCL block parser ──────────────────────────────────────────────────────────

var blockHeaderRe = regexp.MustCompile(`^([a-z][a-zA-Z0-9_]*)(\s+"[^"]*")*\s*\{`)

func parseTfBlocks(content string) []domain.TerraformBlock {
	lines := strings.Split(content, "\n")
	var blocks []domain.TerraformBlock
	depth := 0
	var current *domain.TerraformBlock
	var bodyLines []string

	for i, line := range lines {
		lineNum := i + 1
		trimmed := strings.TrimSpace(line)

		if current == nil && blockHeaderRe.MatchString(trimmed) {
			b := parseBlockHeader(trimmed, lineNum)
			current = &b
			bodyLines = nil
			depth = 1
			continue
		}

		if current != nil {
			opens := strings.Count(line, "{")
			closes := strings.Count(line, "}")
			depth += opens - closes
			if depth <= 0 {
				current.EndLine = lineNum
				current.Content = strings.Join(bodyLines, "\n")
				blocks = append(blocks, *current)
				current = nil
				depth = 0
			} else {
				bodyLines = append(bodyLines, line)
			}
		}
	}
	return blocks
}

func parseBlockHeader(line string, lineNum int) domain.TerraformBlock {
	parts := strings.Fields(strings.TrimSuffix(strings.TrimSpace(line), "{"))
	if len(parts) == 0 {
		return domain.TerraformBlock{StartLine: lineNum}
	}
	blockType := parts[0]
	var labels []string
	for _, p := range parts[1:] {
		labels = append(labels, strings.Trim(p, `"`))
	}
	return domain.TerraformBlock{BlockType: blockType, Labels: labels, StartLine: lineNum}
}

func findBlock(blocks []domain.TerraformBlock, blockType string, labels []string) *domain.TerraformBlock {
	for i := range blocks {
		b := &blocks[i]
		if b.BlockType != blockType {
			continue
		}
		if len(b.Labels) != len(labels) {
			continue
		}
		match := true
		for j, l := range labels {
			if b.Labels[j] != l {
				match = false
				break
			}
		}
		if match {
			return b
		}
	}
	return nil
}

// getBlockAttribute finds the raw value for attrKey in block content.
var attrRe = regexp.MustCompile(`^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.+)$`)

func getBlockAttribute(content string, key string) string {
	for _, line := range strings.Split(content, "\n") {
		m := attrRe.FindStringSubmatch(line)
		if len(m) == 3 && m[1] == key {
			return strings.TrimSpace(m[2])
		}
	}
	return ""
}

// setBlockAttribute replaces the value for attrKey and returns the updated content.
// Returns empty string when the attribute is not found.
func setBlockAttribute(content string, key string, newValue string) string {
	lines := strings.Split(content, "\n")
	found := false
	for i, line := range lines {
		m := attrRe.FindStringSubmatch(line)
		if len(m) == 3 && m[1] == key {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			lines[i] = fmt.Sprintf("%s%s = %s", indent, key, newValue)
			found = true
			break
		}
	}
	if !found {
		return ""
	}
	return strings.Join(lines, "\n")
}

// replaceBlockContent substitutes block.Content in the original file content.
func replaceBlockContent(fileContent string, block *domain.TerraformBlock, newBlockContent string) string {
	fileLines := strings.Split(fileContent, "\n")
	// block spans from StartLine to EndLine (1-based, inclusive).
	// Content is lines[StartLine .. EndLine-2] (header and closing brace excluded).
	newLines := make([]string, 0, len(fileLines))
	newLines = append(newLines, fileLines[:block.StartLine]...)
	newLines = append(newLines, strings.Split(newBlockContent, "\n")...)
	if block.EndLine <= len(fileLines) {
		newLines = append(newLines, fileLines[block.EndLine-1:]...)
	}
	return strings.Join(newLines, "\n")
}

// ── HCL validation ────────────────────────────────────────────────────────────

func validateHCL(content string) []domain.ValidationError {
	var errs []domain.ValidationError
	depth := 0
	inHeredoc := false
	heredocEnd := ""

	for i, line := range strings.Split(content, "\n") {
		lineNum := i + 1
		trimmed := strings.TrimSpace(line)

		if inHeredoc {
			if trimmed == heredocEnd {
				inHeredoc = false
				heredocEnd = ""
			}
			continue
		}

		if idx := strings.Index(trimmed, "<<"); idx >= 0 {
			tag := strings.TrimSpace(trimmed[idx+2:])
			if tag != "" && !strings.Contains(tag, " ") {
				inHeredoc = true
				heredocEnd = tag
			}
		}

		for _, ch := range trimmed {
			switch ch {
			case '{':
				depth++
			case '}':
				depth--
				if depth < 0 {
					errs = append(errs, domain.ValidationError{Line: lineNum, Message: "unexpected closing brace"})
					depth = 0
				}
			}
		}

		// Top-level block header check.
		if depth == 1 && blockHeaderRe.MatchString(trimmed) {
			// Valid block start.
		}
	}

	if depth != 0 {
		errs = append(errs, domain.ValidationError{Line: 0, Message: fmt.Sprintf("unbalanced braces: %d unclosed block(s)", depth)})
	}
	if inHeredoc {
		errs = append(errs, domain.ValidationError{Line: 0, Message: fmt.Sprintf("unterminated heredoc: missing %q", heredocEnd)})
	}
	return errs
}

// ── .tfvars parser ────────────────────────────────────────────────────────────

var tfvarRe = regexp.MustCompile(`^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.+)$`)

func parseTfvars(content string) []domain.TfVar {
	var vars []domain.TfVar
	for _, line := range strings.Split(content, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "//") {
			continue
		}
		m := tfvarRe.FindStringSubmatch(line)
		if len(m) == 3 {
			vars = append(vars, domain.TfVar{Key: m[1], RawValue: strings.TrimSpace(m[2])})
		}
	}
	return vars
}

func setTfvar(content string, key string, value string) string {
	lines := strings.Split(content, "\n")
	replaced := false
	for i, line := range lines {
		m := tfvarRe.FindStringSubmatch(line)
		if len(m) == 3 && m[1] == key {
			lines[i] = fmt.Sprintf("%s = %s", key, value)
			replaced = true
			break
		}
	}
	if replaced {
		return strings.Join(lines, "\n")
	}
	trailing := ""
	joined := strings.Join(lines, "\n")
	if content != "" && !strings.HasSuffix(content, "\n") {
		trailing = "\n"
	}
	return joined + trailing + fmt.Sprintf("%s = %s\n", key, value)
}
