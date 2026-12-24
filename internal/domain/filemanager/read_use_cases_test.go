package filemanager

import (
	"strconv"
	"strings"
	"testing"
)

// repeatLines pads content with numbered filler lines so the file crosses the
// outlineMinLines threshold without polluting each test's real assertions.
func repeatLines(prefix string, n int) string {
	var sb strings.Builder
	for i := 0; i < n; i++ {
		sb.WriteString(prefix)
		sb.WriteString(" filler line ")
		sb.WriteString(strconv.Itoa(i))
		sb.WriteString("\n")
	}
	return sb.String()
}

func TestReadFile_LargeMDWithoutRangeReturnsOutline(t *testing.T) {
	content := "## Section One\n" + repeatLines("a", 50) +
		"## Section Two\n" + repeatLines("b", 50)
	abs := writeTempFile(t, "guide.md", content)

	result, err := ReadFile(abs, 0, 0)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !result.IsOutline {
		t.Fatalf("IsOutline = false, want true for a %d-line .md with 2 headings", result.TotalLines)
	}
	if len(result.Outline) != 2 {
		t.Fatalf("len(Outline) = %d, want 2", len(result.Outline))
	}
	if result.Outline[0].Heading != "Section One" || result.Outline[1].Heading != "Section Two" {
		t.Errorf("Outline headings = %+v, want [Section One, Section Two]", result.Outline)
	}
	if result.Outline[0].StartLine != 1 || result.Outline[0].EndLine != 51 {
		t.Errorf("Outline[0] range = [%d,%d], want [1,51]", result.Outline[0].StartLine, result.Outline[0].EndLine)
	}
	if result.Content != "" {
		t.Errorf("Content = %q, want empty in outline mode", result.Content)
	}
	if result.Hint == "" {
		t.Error("Hint is empty, want a pointer to file_read-section/offset-limit")
	}
}

func TestReadFile_SmallMDWithoutRangeReturnsFullDump(t *testing.T) {
	content := "## Only Section\n\nshort content\n"
	abs := writeTempFile(t, "small.md", content)

	result, err := ReadFile(abs, 0, 0)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if result.IsOutline {
		t.Fatal("IsOutline = true, want false for a small .md file below the threshold")
	}
	if !strings.Contains(result.Content, "short content") {
		t.Errorf("Content = %q, want the file body", result.Content)
	}
}

func TestReadFile_ExplicitRangeBypassesOutline(t *testing.T) {
	content := "## Section One\n" + repeatLines("a", 50) +
		"## Section Two\n" + repeatLines("b", 50)
	abs := writeTempFile(t, "guide.md", content)

	result, err := ReadFile(abs, 1, 10)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if result.IsOutline {
		t.Fatal("IsOutline = true, want false when offset/limit are explicit")
	}
	if result.ReturnedLines != 10 {
		t.Errorf("ReturnedLines = %d, want 10", result.ReturnedLines)
	}
}

func TestReadFile_NonMDNeverReturnsOutline(t *testing.T) {
	content := "# Not Markdown\n" + repeatLines("a", 100)
	abs := writeTempFile(t, "notes.txt", content)

	result, err := ReadFile(abs, 0, 0)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if result.IsOutline {
		t.Fatal("IsOutline = true, want false for a non-.md file regardless of size/headings")
	}
}

func TestBuildOutline_NestedHeadingsEndAtNextSameOrHigherLevel(t *testing.T) {
	lines := strings.Split("# Top\ntext\n## Sub A\nmore\n## Sub B\nend", "\n")
	outline := buildOutline(lines)
	if len(outline) != 3 {
		t.Fatalf("len(outline) = %d, want 3", len(outline))
	}
	if outline[0].EndLine != 6 {
		t.Errorf("Top.EndLine = %d, want 6 (EOF, no same-or-higher heading follows)", outline[0].EndLine)
	}
	if outline[1].EndLine != 4 {
		t.Errorf("Sub A.EndLine = %d, want 4 (line before Sub B)", outline[1].EndLine)
	}
}

