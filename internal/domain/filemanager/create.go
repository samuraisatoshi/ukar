package filemanager

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"gopkg.in/yaml.v3"
	"howett.net/plist"
)

// ErrFileExists is returned by CreateFile when the target path already exists
// and overwrite is false.
var ErrFileExists = errors.New("file already exists")

// FileCreateResult holds the outcome of a file creation.
type FileCreateResult struct {
	Path      string `json:"path"`
	FileType  string `json:"file_type"`
	SizeBytes int64  `json:"size_bytes"`
	Overwrite bool   `json:"overwrite"`
}

// extToType maps known extensions to their canonical renderer name.
var extToType = map[string]string{
	".json":  "json",
	".yaml":  "yaml",
	".yml":   "yaml",
	".toml":  "toml",
	".md":    "md",
	".go":    "go",
	".ts":    "ts",
	".tsx":   "ts",
	".js":    "js",
	".jsx":   "js",
	".py":    "py",
	".kt":    "kt",
	".rs":    "rs",
	".xml":   "xml",
	".plist": "plist",
}

// validTypes lists all renderer names accepted by CreateFile.
var validTypes = []string{
	"json", "yaml", "toml", "md", "go", "ts", "js", "py", "kt", "rs", "xml", "plist", "raw",
}

// CreateFile creates a new file at absPath rendered according to fileType.
// If fileType is "" it is inferred from the file extension.
// Returns ErrFileExists when overwrite is false and the file already exists.
func CreateFile(absPath, fileType string, content map[string]any, overwrite bool) (FileCreateResult, error) {
	if isBlocked(absPath) {
		return FileCreateResult{}, fmt.Errorf("writing '%s' is blocked: sensitive file type", filepath.Base(absPath))
	}

	if _, err := os.Stat(absPath); err == nil && !overwrite {
		return FileCreateResult{}, ErrFileExists
	}

	resolved := resolveType(absPath, fileType)
	if !slices.Contains(validTypes, resolved) {
		return FileCreateResult{}, fmt.Errorf("unsupported file type %q — valid: %s", resolved, strings.Join(validTypes, ", "))
	}

	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return FileCreateResult{}, fmt.Errorf("mkdir failed: %w", err)
	}

	f, err := os.Create(absPath)
	if err != nil {
		return FileCreateResult{}, fmt.Errorf("create failed: %w", err)
	}
	defer f.Close()

	if err := render(f, resolved, content); err != nil {
		_ = os.Remove(absPath)
		return FileCreateResult{}, fmt.Errorf("render %s failed: %w", resolved, err)
	}

	stat, _ := os.Stat(absPath)
	size := int64(0)
	if stat != nil {
		size = stat.Size()
	}
	return FileCreateResult{
		Path:      absPath,
		FileType:  resolved,
		SizeBytes: size,
		Overwrite: overwrite,
	}, nil
}

// resolveType returns the explicit fileType when set, otherwise maps the extension.
// Falls back to "raw" when no mapping exists.
func resolveType(absPath, fileType string) string {
	if fileType != "" {
		return strings.ToLower(fileType)
	}
	ext := strings.ToLower(filepath.Ext(absPath))
	if t, ok := extToType[ext]; ok {
		return t
	}
	return "raw"
}

// render writes formatted content to w according to the resolved type.
func render(w io.Writer, fileType string, content map[string]any) error {
	switch fileType {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(content)

	case "yaml":
		enc := yaml.NewEncoder(w)
		enc.SetIndent(2)
		return enc.Encode(content)

	case "toml":
		return toml.NewEncoder(w).Encode(content)

	case "xml":
		return renderXML(w, content)

	case "plist":
		enc := plist.NewEncoder(w)
		enc.Indent("  ")
		return enc.Encode(content)

	case "md":
		return renderMarkdown(w, content)

	case "go":
		return renderGo(w, content)

	case "ts":
		return renderTS(w, content)

	case "js":
		return renderJS(w, content)

	case "py":
		return renderPy(w, content)

	case "kt":
		return renderKotlin(w, content)

	case "rs":
		return renderRust(w, content)

	case "raw":
		if body, ok := content["body"]; ok {
			_, err := fmt.Fprint(w, body)
			return err
		}
		return nil

	default:
		return fmt.Errorf("no renderer for %q", fileType)
	}
}

// renderXML encodes content as indented XML under a <root> element.
func renderXML(w io.Writer, content map[string]any) error {
	type kv struct {
		XMLName xml.Name
		Value   string `xml:",chardata"`
	}
	type root struct {
		XMLName xml.Name `xml:"root"`
		Items   []kv
	}
	r := root{}
	for k, v := range content {
		r.Items = append(r.Items, kv{XMLName: xml.Name{Local: k}, Value: fmt.Sprintf("%v", v)})
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(r); err != nil {
		return err
	}
	return enc.Flush()
}

// renderMarkdown writes a minimal Markdown document.
// Recognised keys: title (string), body (string).
func renderMarkdown(w io.Writer, content map[string]any) error {
	if title, ok := content["title"]; ok {
		fmt.Fprintf(w, "# %v\n\n", title)
	}
	if body, ok := content["body"]; ok {
		fmt.Fprintf(w, "%v\n", body)
	}
	return nil
}

// renderGo writes a Go source skeleton.
// Recognised keys: package (string), body (string).
func renderGo(w io.Writer, content map[string]any) error {
	pkg := "main"
	if p, ok := content["package"]; ok {
		pkg = fmt.Sprintf("%v", p)
	}
	fmt.Fprintf(w, "package %s\n", pkg)
	if body, ok := content["body"]; ok {
		fmt.Fprintf(w, "\n%v\n", body)
	}
	return nil
}

// renderTS writes a TypeScript source skeleton.
// Recognised keys: body (string).
func renderTS(w io.Writer, content map[string]any) error {
	if body, ok := content["body"]; ok {
		fmt.Fprintf(w, "%v\n", body)
		return nil
	}
	fmt.Fprint(w, "export {};\n")
	return nil
}

// renderJS writes a JavaScript source skeleton.
// Recognised keys: body (string).
func renderJS(w io.Writer, content map[string]any) error {
	if body, ok := content["body"]; ok {
		fmt.Fprintf(w, "%v\n", body)
		return nil
	}
	fmt.Fprint(w, "'use strict';\n")
	return nil
}

// renderPy writes a Python source skeleton.
// Recognised keys: body (string).
func renderPy(w io.Writer, content map[string]any) error {
	if body, ok := content["body"]; ok {
		fmt.Fprintf(w, "%v\n", body)
		return nil
	}
	return nil
}

// renderKotlin writes a Kotlin source skeleton.
// Recognised keys: package (string), body (string).
func renderKotlin(w io.Writer, content map[string]any) error {
	if pkg, ok := content["package"]; ok {
		fmt.Fprintf(w, "package %v\n\n", pkg)
	}
	if body, ok := content["body"]; ok {
		fmt.Fprintf(w, "%v\n", body)
	}
	return nil
}

// renderRust writes a Rust source skeleton.
// Recognised keys: body (string).
func renderRust(w io.Writer, content map[string]any) error {
	if body, ok := content["body"]; ok {
		fmt.Fprintf(w, "%v\n", body)
		return nil
	}
	return nil
}
