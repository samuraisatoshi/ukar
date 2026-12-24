package ibominfra

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/ibom"
)

// GcpCodeScanner implements ibom.CodebaseScannerPort by walking source files
// and detecting environment variable accesses and GCP resource literal references.
type GcpCodeScanner struct{}

// NewGcpCodeScanner constructs a GcpCodeScanner.
func NewGcpCodeScanner() *GcpCodeScanner { return &GcpCodeScanner{} }

// Compile-time interface check.
var _ ibom.CodebaseScannerPort = (*GcpCodeScanner)(nil)

// Scan walks workspaceDir and returns all detected code dependencies.
func (s *GcpCodeScanner) Scan(_ context.Context, workspaceDir string) ([]ibom.CodeDependency, error) {
	if _, err := os.Stat(workspaceDir); err != nil {
		return nil, fmt.Errorf("ibom scanner: workspace not found: %w", err)
	}

	seen := make(map[string]struct{})
	var deps []ibom.CodeDependency

	err := filepath.WalkDir(workspaceDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip inaccessible entries
		}
		if d.IsDir() && skipDir(d.Name()) {
			return filepath.SkipDir
		}
		if !sourceFile(d.Name()) {
			return nil
		}
		found, scanErr := scanFile(path)
		if scanErr != nil {
			return nil // skip unreadable files
		}
		rel, _ := filepath.Rel(workspaceDir, path)
		for _, dep := range found {
			dep.SourceFile = rel
			key := string(dep.Type) + "::" + dep.Name + "::" + dep.SourceFile
			if _, dup := seen[key]; !dup {
				seen[key] = struct{}{}
				deps = append(deps, dep)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deps, nil
}

// skipDir lists directories that should not be walked.
func skipDir(name string) bool {
	switch name {
	case ".git", "node_modules", "vendor", ".cache", "dist", "build",
		"__pycache__", ".venv", ".idea", ".vscode":
		return true
	}
	return false
}

// sourceFile reports whether a filename has a supported extension.
func sourceFile(name string) bool {
	switch filepath.Ext(name) {
	case ".go", ".ts", ".js", ".py":
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Per-file scanners
// ---------------------------------------------------------------------------

// envVarPatterns captures env var names per language.
var envVarPatterns = []*regexp.Regexp{
	// Go:  os.Getenv("KEY")  or  os.LookupEnv("KEY")
	regexp.MustCompile(`os\.(?:Getenv|LookupEnv)\("([A-Z][A-Z0-9_]{1,63})"\)`),
	// JS/TS: process.env.KEY  or  process.env["KEY"]
	regexp.MustCompile(`process\.env(?:\.([A-Z][A-Z0-9_]{1,63})|\["([A-Z][A-Z0-9_]{1,63})"\])`),
	// Python: os.environ.get("KEY")  or  os.environ["KEY"]  or  os.getenv("KEY")
	regexp.MustCompile(`os\.(?:environ\.get|environ\[|getenv)\("([A-Z][A-Z0-9_]{1,63})"`),
}

// literalPatterns detects GCP resource literal references.
var literalPatterns = []struct {
	re      *regexp.Regexp
	depType ibom.DependencyType
}{
	{regexp.MustCompile(`gs://([a-z0-9_\-]{3,63})`), ibom.DependencyBucket},
	{regexp.MustCompile(`projects/[^/]+/secrets/([a-zA-Z0-9_\-]{1,255})`), ibom.DependencySecret},
	{regexp.MustCompile(`projects/[^/]+/topics/([a-zA-Z0-9_\-]{3,255})`), ibom.DependencyPubSub},
	{regexp.MustCompile(`projects/[^/]+/subscriptions/([a-zA-Z0-9_\-]{3,255})`), ibom.DependencyPubSub},
}

func scanFile(path string) ([]ibom.CodeDependency, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var deps []ibom.CodeDependency
	scanner := bufio.NewScanner(f)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()

		// Env var patterns.
		for _, re := range envVarPatterns {
			for _, m := range re.FindAllStringSubmatch(line, -1) {
				name := firstNonEmpty(m[1:])
				if name == "" || ibom.IsBuiltin(name) {
					continue
				}
				deps = append(deps, ibom.CodeDependency{
					Type: classifyEnvVar(name),
					Name: name,
					Line: lineNum,
				})
			}
		}

		// GCP literal patterns.
		for _, lp := range literalPatterns {
			for _, m := range lp.re.FindAllStringSubmatch(line, -1) {
				name := m[1]
				if name == "" {
					continue
				}
				deps = append(deps, ibom.CodeDependency{
					Type: lp.depType,
					Name: name,
					Line: lineNum,
				})
			}
		}
	}
	return deps, scanner.Err()
}

// classifyEnvVar maps an env var name to the most specific DependencyType.
func classifyEnvVar(name string) ibom.DependencyType {
	up := strings.ToUpper(name)
	switch {
	case containsAny(up, "SECRET", "PASSWORD", "PASSWD", "TOKEN", "API_KEY", "APIKEY", "CREDENTIAL", "PRIVATE_KEY"):
		return ibom.DependencySecret
	case containsAny(up, "BUCKET", "GCS", "STORAGE"):
		return ibom.DependencyBucket
	case containsAny(up, "PUBSUB", "TOPIC", "SUBSCRIPTION"):
		return ibom.DependencyPubSub
	case containsAny(up, "QUEUE", "SQS"):
		return ibom.DependencyQueue
	case containsAny(up, "PARAM", "CONFIG", "SETTING", "FEATURE_FLAG"):
		return ibom.DependencyParameter
	case containsAny(up, "_URL", "_HOST", "_ENDPOINT", "_SERVICE", "_BASE"):
		return ibom.DependencyServiceURL
	default:
		return ibom.DependencyEnvVar
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func firstNonEmpty(ss []string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
