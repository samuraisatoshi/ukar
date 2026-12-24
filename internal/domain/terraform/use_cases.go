package terraform

import (
	"context"
	"fmt"
	"strings"
)

// TerraformService exposes the 7 HCL file operations as domain use-cases.
// It depends only on TerraformRepository — no infrastructure imports.
type TerraformService struct {
	repo TerraformRepository
}

// NewTerraformService constructs a TerraformService.
func NewTerraformService(repo TerraformRepository) *TerraformService {
	return &TerraformService{repo: repo}
}

// ListCmd carries input for the List use-case.
type ListCmd struct {
	Path string
}

// ListResult is the output of the List use-case.
type ListResult struct {
	Path   string
	Blocks []BlockSummary
}

// BlockSummary is a compact view of a parsed block (no attribute content).
type BlockSummary struct {
	Ref       string
	StartLine int
	EndLine   int
}

// List returns all top-level blocks in a .tf file.
func (s *TerraformService) List(ctx context.Context, cmd ListCmd) (ListResult, error) {
	blocks, err := s.repo.List(ctx, cmd.Path)
	if err != nil {
		return ListResult{}, err
	}
	summaries := make([]BlockSummary, len(blocks))
	for i, b := range blocks {
		parts := append([]string{b.BlockType}, b.Labels...)
		summaries[i] = BlockSummary{
			Ref:       strings.Join(parts, "."),
			StartLine: b.StartLine,
			EndLine:   b.EndLine,
		}
	}
	return ListResult{Path: cmd.Path, Blocks: summaries}, nil
}

// GetCmd carries input for the Get use-case.
type GetCmd struct {
	Path     string
	BlockRef string
}

// GetResult is the output of the Get use-case.
type GetResult struct {
	Ref   string
	Value string
}

// Get reads a block or attribute via dot-notation reference.
func (s *TerraformService) Get(ctx context.Context, cmd GetCmd) (GetResult, error) {
	ref, err := parseRef(cmd.BlockRef)
	if err != nil {
		return GetResult{}, err
	}
	value, err := s.repo.Get(ctx, cmd.Path, ref)
	if err != nil {
		return GetResult{}, err
	}
	return GetResult{Ref: cmd.BlockRef, Value: value}, nil
}

// SetCmd carries input for the Set use-case.
type SetCmd struct {
	Path     string
	BlockRef string
	NewValue string
}

// Set updates an attribute identified by dot-notation reference.
func (s *TerraformService) Set(ctx context.Context, cmd SetCmd) error {
	ref, err := parseRef(cmd.BlockRef)
	if err != nil {
		return err
	}
	if ref.AttrKey == "" {
		return fmt.Errorf("block_ref must include an attribute key")
	}
	return s.repo.Set(ctx, cmd.Path, ref, cmd.NewValue)
}

// AddResourceCmd carries input for the AddResource use-case.
type AddResourceCmd struct {
	Path       string
	BlockType  string
	Labels     []string
	Attributes map[string]string
}

// AddResource appends a new HCL block to a .tf file.
func (s *TerraformService) AddResource(ctx context.Context, cmd AddResourceCmd) error {
	return s.repo.AddResource(ctx, cmd.Path, cmd.BlockType, cmd.Labels, cmd.Attributes)
}

// ValidateCmd carries input for the Validate use-case.
type ValidateCmd struct {
	Path string
}

// ValidateResult is the output of the Validate use-case.
type ValidateResult struct {
	Valid  bool
	Errors []ValidationError
}

// Validate performs structural HCL syntax checking on a .tf file.
func (s *TerraformService) Validate(ctx context.Context, cmd ValidateCmd) (ValidateResult, error) {
	errs, err := s.repo.Validate(ctx, cmd.Path)
	if err != nil {
		return ValidateResult{}, err
	}
	return ValidateResult{Valid: len(errs) == 0, Errors: errs}, nil
}

// VarsGetCmd carries input for the VarsGet use-case.
type VarsGetCmd struct {
	Path string
	Key  string
}

// VarsGetResult is the output of the VarsGet use-case.
type VarsGetResult struct {
	Path string
	Vars []TfVar
}

// VarsGet reads variables from a .tfvars file.
func (s *TerraformService) VarsGet(ctx context.Context, cmd VarsGetCmd) (VarsGetResult, error) {
	vars, err := s.repo.VarsGet(ctx, cmd.Path, cmd.Key)
	if err != nil {
		return VarsGetResult{}, err
	}
	return VarsGetResult{Path: cmd.Path, Vars: vars}, nil
}

// VarsSetCmd carries input for the VarsSet use-case.
type VarsSetCmd struct {
	Path  string
	Key   string
	Value string
}

// VarsSet writes or updates a variable in a .tfvars file.
func (s *TerraformService) VarsSet(ctx context.Context, cmd VarsSetCmd) error {
	return s.repo.VarsSet(ctx, cmd.Path, cmd.Key, cmd.Value)
}

// ── Internal helpers ───────────────────────────────────────────────────────────

// parseRef splits a dot-notation block reference into BlockRef.
// For blocks with 2 labels (resource, data): type.label1.label2[.attr]
// For blocks with 1 label (variable, output, module, provider): type.label[.attr]
// For blocks with 0 labels (locals, terraform): type[.attr]
func parseRef(ref string) (BlockRef, error) {
	if ref == "" {
		return BlockRef{}, fmt.Errorf("block_ref must not be empty")
	}
	parts := strings.SplitN(ref, ".", -1)
	if len(parts) < 1 {
		return BlockRef{}, fmt.Errorf("invalid block_ref: %q", ref)
	}
	blockType := parts[0]

	// Determine how many labels this block type uses.
	switch blockType {
	case "resource", "data":
		// 2 labels: resource.TYPE.NAME[.attr]
		if len(parts) < 3 {
			return BlockRef{BlockType: blockType, Labels: parts[1:]}, nil
		}
		labels := parts[1:3]
		attrKey := ""
		if len(parts) > 3 {
			attrKey = strings.Join(parts[3:], ".")
		}
		return BlockRef{BlockType: blockType, Labels: labels, AttrKey: attrKey}, nil
	case "locals", "terraform":
		// 0 labels: locals[.attr]
		attrKey := ""
		if len(parts) > 1 {
			attrKey = strings.Join(parts[1:], ".")
		}
		return BlockRef{BlockType: blockType, Labels: nil, AttrKey: attrKey}, nil
	default:
		// 1 label: variable.NAME[.attr], output.NAME[.attr], etc.
		if len(parts) < 2 {
			return BlockRef{BlockType: blockType}, nil
		}
		labels := []string{parts[1]}
		attrKey := ""
		if len(parts) > 2 {
			attrKey = strings.Join(parts[2:], ".")
		}
		return BlockRef{BlockType: blockType, Labels: labels, AttrKey: attrKey}, nil
	}
}
