package gradle

// Dependency represents a Gradle dependency declaration.
type Dependency struct {
	Scope   string `json:"scope"`
	Group   string `json:"group"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Raw     string `json:"raw"`
}

// GetResult is returned by Get.
type GetResult struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Found bool   `json:"found"`
	Line  int    `json:"line"`
}

// SetResult is returned by Set.
type SetResult struct {
	Key     string `json:"key"`
	OldValue string `json:"old_value,omitempty"`
	NewValue string `json:"new_value"`
	Line    int    `json:"line"`
	Created bool   `json:"created"`
}

// SearchResult is returned by Search.
type SearchResult struct {
	Pattern string   `json:"pattern"`
	Matches []Match  `json:"matches"`
	Count   int      `json:"count"`
}

// Match is a single search result line.
type Match struct {
	Line    int    `json:"line"`
	Content string `json:"content"`
}

// ListDepsResult is returned by ListDeps.
type ListDepsResult struct {
	FilePath     string       `json:"file_path"`
	Dependencies []Dependency `json:"dependencies"`
	Count        int          `json:"count"`
}

// SchemaResult is returned by Schema.
type SchemaResult struct {
	FilePath string         `json:"file_path"`
	Sections []string       `json:"sections"`
	Keys     map[string]int `json:"keys"`
}
