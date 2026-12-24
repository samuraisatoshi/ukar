package terraform

// TerraformModule represents a directory containing .tf and .tfvars files.
type TerraformModule struct {
	// Path is the filesystem path to the module directory or a specific .tf file.
	Path string
}

// TerraformResource is a parsed HCL block with its attributes.
type TerraformResource struct {
	// Type is the HCL block type (resource, variable, output, locals, module, provider, data, terraform).
	Type string
	// Name is the dot-joined labels of the block (e.g. "google_compute_instance.my_vm").
	Name string
	// Attributes contains the raw HCL key-value pairs found in the block body.
	Attributes map[string]string
}

// TerraformBlock is a parsed top-level block from a .tf file.
type TerraformBlock struct {
	// BlockType is the HCL keyword (resource, variable, output, …).
	BlockType string
	// Labels are the quoted identifiers after the block type.
	Labels []string
	// StartLine is the 1-based line where the block header appears.
	StartLine int
	// EndLine is the 1-based line of the closing brace.
	EndLine int
	// Content is the raw text inside the braces (excluding the braces themselves).
	Content string
}

// BlockRef is the parsed form of a dot-notation block reference.
type BlockRef struct {
	// BlockType is the first segment (resource, variable, …).
	BlockType string
	// Labels are the intermediate segments identifying the block.
	Labels []string
	// AttrKey is the last segment when referencing an attribute; empty means "block only".
	AttrKey string
}

// TfVar is a key-value pair from a .tfvars file.
type TfVar struct {
	Key      string
	RawValue string
}

// ValidationError is a structural HCL error with a source line number.
type ValidationError struct {
	Line    int
	Message string
}
