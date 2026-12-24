package docsummary

import (
	"reflect"
	"testing"
)

// none is the expected Missing of a grounded summary: empty and not nil.
var none = []string{}

func TestCheckGrounding(t *testing.T) {
	tests := []struct {
		name    string
		summary string
		source  string
		want    []string
	}{
		{
			name:    "all items present",
			summary: "The tool `domainmap_query` reads internal/app/x.go and CD-123. It uses MAX_RETRIES, retryCount and GroundingChecker with 512 items.",
			source:  "domainmap_query internal/app/x.go CD-123 MAX_RETRIES retryCount GroundingChecker 512",
			want:    none,
		},
		{
			name:    "invented identifier is flagged",
			summary: "Call `invented_helper` to read the file.",
			source:  "Call read_file to read the file.",
			want:    []string{"invented_helper"},
		},
		{
			name:    "hyphen words are not items",
			summary: "This is a short-term, dry-run and well-known step.",
			source:  "plain text",
			want:    none,
		},
		{
			name:    "plain capitalised words are not items",
			summary: "Overview Summary. Fine. Done.",
			source:  "",
			want:    none,
		},
		{
			name:    "number present",
			summary: "The limit is 512 bytes.",
			source:  "limit: 512 bytes",
			want:    none,
		},
		{
			name:    "number invented",
			summary: "The limit is 4096 bytes.",
			source:  "The limit is 512 bytes.",
			want:    []string{"4096"},
		},
		{
			name:    "single digit is not an item",
			summary: "It has 3 steps.",
			source:  "no digits here",
			want:    none,
		},
		{
			name:    "path of the source is accepted",
			summary: "The code lives in internal/app/service.go.",
			source:  "see internal/app/service.go for details",
			want:    none,
		},
		{
			name:    "invented path is flagged",
			summary: "The code lives in internal/app/other.go.",
			source:  "see internal/app/service.go for details",
			want:    []string{"internal/app/other.go"},
		},
		{
			name:    "path with camelCase part is one item",
			summary: "See internal/app/nameHelper.go now.",
			source:  "",
			want:    []string{"internal/app/nameHelper.go"},
		},
		{
			name:    "id present",
			summary: "Card CD-123 is done.",
			source:  "card cd-123 is in review",
			want:    none,
		},
		{
			name:    "ids invented are flagged once each",
			summary: "Card CT-DSM-05 and CD-123 are done.",
			source:  "Card CD-456 is done.",
			want:    []string{"CD-123", "CT-DSM-05"},
		},
		{
			name:    "UPPER_CASE present",
			summary: "Set `ENV_MODE` to STRICT.",
			source:  "ENV_MODE strict",
			want:    none,
		},
		{
			name:    "UPPER_CASE invented",
			summary: "Use STRICT or LENIENT mode with MAX_DEPTH.",
			source:  "strict mode only",
			want:    []string{"LENIENT", "MAX_DEPTH"},
		},
		{
			name:    "camelCase present",
			summary: "Call retryCount first.",
			source:  "int retryCount = 0;",
			want:    none,
		},
		{
			name:    "camelCase invented",
			summary: "Call retryLimit first.",
			source:  "int retryCount = 0;",
			want:    []string{"retryLimit"},
		},
		{
			name:    "PascalCase invented",
			summary: "Use GroundingChecker here.",
			source:  "Grounding only.",
			want:    []string{"GroundingChecker"},
		},
		{
			name:    "case differences are accepted",
			summary: "Use `Foo_Bar` and FooBaz.",
			source:  "foo_bar foobaz",
			want:    none,
		},
		{
			name:    "white space in a backticked item is accepted",
			summary: "Run `go   test ./...` now.",
			source:  "go test ./...",
			want:    none,
		},
		{
			name:    "line wrap in the source is accepted",
			summary: "Run `go test` now.",
			source:  "go\ntest",
			want:    none,
		},
		{
			name:    "trailing punctuation of a backticked item is cut",
			summary: "Call `foo_bar.` now.",
			source:  "foo_bar",
			want:    none,
		},
		{
			name:    "duplicates are reported once",
			summary: "Use `invented_helper` then invented_helper again and INVENTED_HELPER.",
			source:  "nothing",
			want:    []string{"invented_helper"},
		},
		{
			name:    "first occurrence keeps its spelling",
			summary: "Check Foo_Bar and `foo_bar`.",
			source:  "",
			want:    []string{"Foo_Bar"},
		},
		{
			name:    "missing items are sorted",
			summary: "Use zeta_item, alpha_item and mid_item.",
			source:  "",
			want:    []string{"alpha_item", "mid_item", "zeta_item"},
		},
		{
			name:    "empty summary is grounded",
			summary: "",
			source:  "anything",
			want:    none,
		},
		{
			name:    "item shorter than 3 characters is ignored",
			summary: "Use `ab` and `x` here.",
			source:  "",
			want:    none,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckGrounding(tc.summary, tc.source)
			if !reflect.DeepEqual(got.Missing, tc.want) {
				t.Errorf("Missing = %#v, want %#v", got.Missing, tc.want)
			}
			if wantOK := len(tc.want) == 0; got.OK != wantOK {
				t.Errorf("OK = %v, want %v", got.OK, wantOK)
			}
			if err := got.validate(); err != nil {
				t.Errorf("result breaks the Grounding invariant: %v", err)
			}
		})
	}
}

func TestCheckGrounding_GroundedSummaryShape(t *testing.T) {
	got := CheckGrounding("Call `ref_read` on internal/app/x.go with 512 items.", "ref_read internal/app/x.go 512")
	if !got.OK {
		t.Error("OK is false for a grounded summary")
	}
	if got.Missing == nil {
		t.Error("Missing is nil, want an empty slice")
	}
	if len(got.Missing) != 0 {
		t.Errorf("len(Missing) = %d, want 0", len(got.Missing))
	}
}
