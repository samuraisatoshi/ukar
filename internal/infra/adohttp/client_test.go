package adohttp

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

func TestValidateADOSegments_RejectsEmpty(t *testing.T) {
	cases := []struct {
		name     string
		segments []string
	}{
		{"single empty", []string{""}},
		{"second empty", []string{"org", ""}},
		{"all empty", []string{"", ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateADOSegments(tc.segments...); err == nil {
				t.Error("expected error for empty segment, got nil")
			}
		})
	}
}

func TestValidateADOSegments_AcceptsValid(t *testing.T) {
	if err := validateADOSegments("example-org", "my-project", "ukar"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestPathSeg_EscapesPathTraversal(t *testing.T) {
	got := pathSeg("../../etc/passwd")
	if strings.Contains(got, "/") {
		t.Errorf("pathSeg should encode slashes, got: %q", got)
	}
}

func TestPathSeg_EscapesSpacesAndHash(t *testing.T) {
	got := pathSeg("repo name #1")
	if strings.ContainsAny(got, " #") {
		t.Errorf("pathSeg should encode spaces and hash, got: %q", got)
	}
}

func TestApplyFilter_NoInjection(t *testing.T) {
	base := "https://dev.azure.com/org/proj/_apis/git/pullrequests?api-version=7.1"
	f := adopr.PRFilter{
		SourceBranch: "main&searchCriteria.status=active",
		Status:       "active",
	}
	result := applyFilter(base, f)
	// The injected & must not create an unencoded extra param
	if strings.Contains(result, "searchCriteria.status=active&searchCriteria.status=active") {
		t.Error("query injection succeeded — & was not encoded")
	}
	if !strings.Contains(result, "%26") && !strings.Contains(result, "main%26") {
		t.Errorf("ampersand in branch name should be percent-encoded, got: %s", result)
	}
}

func TestApplyFilter_EmptyFilter_ReturnsBase(t *testing.T) {
	base := "https://base?api-version=7.1"
	if got := applyFilter(base, adopr.PRFilter{}); got != base {
		t.Errorf("empty filter should return base unchanged, got %q", got)
	}
}

func TestPrURL_PathEscapesSegments(t *testing.T) {
	c := &Client{org: "my-org"}
	u := c.prURL("proj/../../evil", "repo", "")
	if strings.Contains(u, "../") {
		t.Errorf("prURL should encode path traversal attempts, got: %s", u)
	}
}
