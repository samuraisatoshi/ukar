package filemanager

// FileReadResult holds paginated file content with line numbers.
type FileReadResult struct {
	Path          string         `json:"path"`
	TotalLines    int            `json:"total_lines"`
	ReturnedLines int            `json:"returned_lines"`
	Offset        int            `json:"offset"`
	Limit         int            `json:"limit"`
	HasMore       bool           `json:"has_more"`
	Content       string         `json:"content"`
	// IsOutline, Outline and Hint are populated instead of Content when the
	// caller omits offset/limit on a large sectioned file (consultive mode,
	// CD-FILE-READ-CONSULTIVE-OUTLINE) — forces picking a section instead of
	// silently truncating to the first 200 lines.
	IsOutline bool           `json:"is_outline,omitempty"`
	Outline   []OutlineEntry `json:"outline,omitempty"`
	Hint      string         `json:"hint,omitempty"`
}

// OutlineEntry is one heading in a consultive-mode outline response.
type OutlineEntry struct {
	Level     int    `json:"level"`
	Heading   string `json:"heading"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// FileReadSectionResult holds a section extracted by heading.
type FileReadSectionResult struct {
	Path      string `json:"path"`
	Heading   string `json:"heading"`
	Content   string `json:"content"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// FileSearchMatch is one regex match with surrounding context lines.
type FileSearchMatch struct {
	LineNumber int      `json:"line_number"`
	Line       string   `json:"line"`
	Context    []string `json:"context"`
}

// FileSearchResult holds all matches for a pattern in a file.
type FileSearchResult struct {
	Path       string            `json:"path"`
	Pattern    string            `json:"pattern"`
	MatchCount int               `json:"match_count"`
	Matches    []FileSearchMatch `json:"matches"`
}

// FileInfoResult holds metadata about a file without its content.
type FileInfoResult struct {
	Path        string `json:"path"`
	Exists      bool   `json:"exists"`
	Extension   string `json:"extension"`
	SizeBytes   int64  `json:"size_bytes"`
	Lines       int    `json:"lines"`
	IsDirectory bool   `json:"is_directory"`
}
