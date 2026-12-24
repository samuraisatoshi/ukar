package oracledigest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testGuideWithTable = `title: Demo guide
domain: governance
related_tools: [cardtask_move]
tags: [cardtask, move]
search_phrases:
  - demo phrase one
  - demo phrase two
  - demo phrase three

## overview

Texto original do overview.

## overview-parameters

| Name | Type |
|------|------|
| id | string |

## overview-example

` + "```\nexample code\n```" + `
`

func writeGuide(t *testing.T, dir, slug, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, slug+".md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write guide %s: %v", slug, err)
	}
}

func TestBackfillGuide_WritesDigestGuideWithFrontmatterAndSections(t *testing.T) {
	dir := t.TempDir()
	writeGuide(t, dir, "demo", testGuideWithTable)
	svc := NewBackfillService(NewDigestService(&fakeLocalInference{response: "Digest denso."}), dir)

	result, err := svc.BackfillGuide(context.Background(), "demo")
	if err != nil {
		t.Fatalf("BackfillGuide: %v", err)
	}
	if result.GuideSlug != "demo" {
		t.Errorf("GuideSlug = %q, want demo", result.GuideSlug)
	}
	// overview + overview-parameters digested; overview-example copied verbatim (not digested).
	if result.SectionsProcessed != 2 {
		t.Errorf("SectionsProcessed = %d, want 2 (example section must not count as digested)", result.SectionsProcessed)
	}

	data, err := os.ReadFile(filepath.Join(dir, "demo-digest.md"))
	if err != nil {
		t.Fatalf("read written digest guide: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "title: Demo guide (agent digest)") {
		t.Errorf("digest guide missing suffixed title; got:\n%s", content)
	}
	if !strings.Contains(content, "related_tools: [cardtask_move]") {
		t.Errorf("digest guide missing copied related_tools; got:\n%s", content)
	}
	if !strings.Contains(content, "tags: [cardtask, move]") {
		t.Errorf("digest guide missing copied tags; got:\n%s", content)
	}
	if !strings.Contains(content, "search_phrases:\n  - demo phrase one") {
		t.Errorf("digest guide missing copied search_phrases block; got:\n%s", content)
	}
	if !strings.Contains(content, "## overview\n") || !strings.Contains(content, "## overview-parameters\n") {
		t.Errorf("digest guide missing expected sections under their ORIGINAL slugs; got:\n%s", content)
	}
	if !strings.Contains(content, "## overview-example\n\n```\nexample code\n```") {
		t.Errorf("digest guide must copy the -example section verbatim (needed for the canonical-section lint); got:\n%s", content)
	}
}

func TestBackfillGuide_UnknownGuide_ErrorsWithContext(t *testing.T) {
	svc := NewBackfillService(NewDigestService(&fakeLocalInference{response: "x"}), t.TempDir())

	_, err := svc.BackfillGuide(context.Background(), "does-not-exist")
	if err == nil || !strings.Contains(err.Error(), "does-not-exist") {
		t.Fatalf("BackfillGuide error = %v, want it to name the missing guide", err)
	}
}

func TestBackfillGuide_GenerationFailure_WritesNoPartialFile(t *testing.T) {
	dir := t.TempDir()
	writeGuide(t, dir, "demo", testGuideWithTable)
	wantErr := errors.New("ollama: connection refused")
	svc := NewBackfillService(NewDigestService(&fakeLocalInference{err: wantErr}), dir)

	_, err := svc.BackfillGuide(context.Background(), "demo")
	if err == nil || !errors.Is(err, wantErr) {
		t.Fatalf("BackfillGuide error = %v, want it to wrap %v", err, wantErr)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "demo-digest.md")); statErr == nil {
		t.Fatal("BackfillGuide wrote a digest file despite a generation failure -- must never write a partial/garbage file")
	}
}

func TestAssembleDigestGuide_PureFormat(t *testing.T) {
	fm := sourceFrontmatter{
		Title:              "Demo guide",
		Domain:             "governance",
		RelatedTools:       "[cardtask_move]",
		SearchPhrasesBlock: "search_phrases:\n  - a\n  - b\n  - c",
	}
	sections := []assembledSection{
		{Slug: "overview", Body: "Resumo um."},
		{Slug: "overview-parameters", Body: "Resumo dois."},
	}
	got := AssembleDigestGuide(fm, sections)
	if !strings.HasPrefix(got, "title: Demo guide (agent digest)\ndomain: governance\nrelated_tools: [cardtask_move]\nsearch_phrases:\n  - a\n  - b\n  - c\n\n") {
		t.Errorf("AssembleDigestGuide frontmatter = %q", got)
	}
	if !strings.Contains(got, "## overview\n\nResumo um.\n") {
		t.Errorf("AssembleDigestGuide missing first section under its original slug; got:\n%s", got)
	}
	if !strings.Contains(got, "## overview-parameters\n\nResumo dois.\n") {
		t.Errorf("AssembleDigestGuide missing second section under its original slug; got:\n%s", got)
	}
}

func TestListAllSectionSlugs_IncludesExample(t *testing.T) {
	slugs := listAllSectionSlugs(testGuideWithTable)
	want := []string{"overview", "overview-parameters", "overview-example"}
	if len(slugs) != len(want) {
		t.Fatalf("listAllSectionSlugs = %v, want %v", slugs, want)
	}
	for i := range want {
		if slugs[i] != want[i] {
			t.Errorf("listAllSectionSlugs[%d] = %q, want %q", i, slugs[i], want[i])
		}
	}
}
