package terraform

import "context"

// TerraformRepository defines file-based HCL operations.
// Implementations must perform ZERO subprocess execution — all ops are
// pure file reads/writes with line-based HCL parsing.
type TerraformRepository interface {
	// List returns all top-level blocks parsed from the .tf file at path.
	List(ctx context.Context, path string) ([]TerraformBlock, error)

	// Get reads a single attribute or block content identified by ref.
	// Returns ErrBlockNotFound when the block does not exist.
	// Returns ErrAttrNotFound when the block exists but attrKey does not.
	Get(ctx context.Context, path string, ref BlockRef) (string, error)

	// Set updates an existing attribute in-place identified by ref.
	// Returns ErrBlockNotFound or ErrAttrNotFound when the target is absent.
	Set(ctx context.Context, path string, ref BlockRef, newValue string) error

	// AddResource appends a new HCL block to the .tf file at path.
	// Creates the file if it does not exist.
	AddResource(ctx context.Context, path string, blockType string, labels []string, attributes map[string]string) error

	// Validate checks the structural HCL syntax of the .tf file at path.
	// Returns a nil slice when no errors are found.
	Validate(ctx context.Context, path string) ([]ValidationError, error)

	// VarsGet reads variables from a .tfvars file.
	// When key is empty, all variables are returned.
	// Returns ErrVarNotFound when a specific key is absent.
	VarsGet(ctx context.Context, path string, key string) ([]TfVar, error)

	// VarsSet writes or updates a variable in a .tfvars file.
	// Creates the file if it does not exist.
	VarsSet(ctx context.Context, path string, key string, value string) error
}

// Sentinel errors returned by TerraformRepository implementations.
const (
	ErrBlockNotFound   terraformError = "terraform: block not found"
	ErrAttrNotFound    terraformError = "terraform: attribute not found"
	ErrVarNotFound     terraformError = "terraform: variable not found"
	ErrPathTraversal   terraformError = "terraform: path traversal not allowed"
	ErrInvalidFileType terraformError = "terraform: expected .tf or .tfvars file"
)

type terraformError string

func (e terraformError) Error() string { return string(e) }
