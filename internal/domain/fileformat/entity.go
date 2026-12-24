package fileformat

// FileKey is the dot-notation key path used to address a value inside a file.
type FileKey = string

// FileValue is the raw string representation of a value at a given key.
type FileValue = string

// KeyEntry describes one top-level key found in a file.
type KeyEntry struct {
	Key  string `json:"key"`
	Type string `json:"type"`
}

// SchemaResult holds the inferred schema of a file.
type SchemaResult struct {
	FilePath string     `json:"file_path"`
	Keys     []KeyEntry `json:"keys"`
}

// GetResult holds a retrieved value.
type GetResult struct {
	FilePath string     `json:"file_path"`
	Key      FileKey    `json:"key"`
	Value    FileValue  `json:"value"`
}

// SetResult confirms a mutation.
type SetResult struct {
	FilePath string    `json:"file_path"`
	Key      FileKey   `json:"key"`
	Value    FileValue `json:"value"`
}

// DeleteResult confirms a deletion.
type DeleteResult struct {
	FilePath string  `json:"file_path"`
	Key      FileKey `json:"key"`
	Deleted  bool    `json:"deleted"`
}

// SearchMatch is one occurrence found by a search pattern.
type SearchMatch struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// SearchResult holds all matches for a pattern.
type SearchResult struct {
	FilePath string        `json:"file_path"`
	Pattern  string        `json:"pattern"`
	Matches  []SearchMatch `json:"matches"`
}

// ArrayPushResult confirms a value was appended to a JSON array.
type ArrayPushResult struct {
	FilePath string `json:"file_path"`
	Key      string `json:"key"`
	Length   int    `json:"length"`
}

// CommentResult confirms a comment was added to a YAML document.
type CommentResult struct {
	FilePath string `json:"file_path"`
	Key      string `json:"key"`
	Comment  string `json:"comment"`
}
