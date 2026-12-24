package memoryhttp

import (
	"fmt"
	"net/http"
	"testing"

	app "github.com/samuraisatoshi/ukar/internal/app/memoryindex"
	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

func proposedOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	switch {
	case body["proposed"] != nil:
		return body["proposed"].(map[string]any)
	case body["report"] != nil:
		return body["report"].(map[string]any)["proposed"].(map[string]any)
	}
	t.Fatalf("no proposed block in %v", body)
	return nil
}

func TestTheAuditAnswerHasTheHookLengthTheShapeAndTheRunway(t *testing.T) {
	rec := post(server(t, &fakeSvc{report: sampleReport()}), audit, `{}`, ws, "W")
	prop := proposedOf(t, asMap(t, rec))
	if rec.Code != http.StatusOK || prop["hook_chars"] != 47.0 || prop["shape"] != "plain" || prop["runway"] != 11.0 {
		t.Fatalf("status %d, proposed %v", rec.Code, prop)
	}
}

func TestTheRebuildAnswersHaveTheHookLengthTheShapeAndTheRunway(t *testing.T) {
	rc := ds.Receipt{BackupPath: "/b", BackupSHA256: "b", NewSHA256: "n", Bytes: 1}
	for name, svc := range map[string]*fakeSvc{
		"a dry run": {rebuild: app.Rebuild{Report: sampleReport()}},
		"a write":   {rebuild: app.Rebuild{Report: sampleReport(), Applied: true, Receipt: &rc}},
		"unchanged": {rebuild: app.Rebuild{Report: sampleReport(), Unchanged: true}},
		"a refusal": {rebuild: app.Rebuild{Report: sampleReport(), Gates: []string{"a gate"}}, err: fmt.Errorf("%w: a gate", ds.ErrRefused)},
	} {
		rec := post(server(t, svc), rebuild, `{"confirm":true}`, ws, "W")
		prop := proposedOf(t, asMap(t, rec))
		if prop["hook_chars"] != 47.0 || prop["shape"] != "plain" || prop["runway"] != 11.0 {
			t.Errorf("%s: status %d, proposed %v", name, rec.Code, prop)
		}
	}
}

func TestTheLinkShapeIsShownAsLink(t *testing.T) {
	report := sampleReport()
	report.Proposed.Shape = ds.ShapeLink
	if prop := proposedOf(t, asMap(t, post(server(t, &fakeSvc{report: report}), audit, `{}`, ws, "W"))); prop["shape"] != "link" {
		t.Fatalf("proposed %v", prop)
	}
}

func TestARunwayOfZeroAndAHookOfTheMinimumAreShownAsNumbers(t *testing.T) {
	report := sampleReport()
	report.Proposed.Runway, report.Proposed.HookChars = 0, ds.MinHookChars
	prop := proposedOf(t, asMap(t, post(server(t, &fakeSvc{report: report}), audit, `{}`, ws, "W")))
	if v, ok := prop["runway"]; !ok || v != 0.0 || prop["hook_chars"] != 10.0 {
		t.Fatalf("proposed %v: a runway of 0 must be in the answer, because it is the warning", prop)
	}
}
