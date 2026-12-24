package raghttp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type cnRootRepo struct{ roots []domainmap.DomainRoot }

func (r *cnRootRepo) Add(_ context.Context, root domainmap.DomainRoot) error {
	r.roots = append(r.roots, root)
	return nil
}
func (r *cnRootRepo) List(_ context.Context, _ string) ([]domainmap.DomainRoot, error) {
	return r.roots, nil
}
func (r *cnRootRepo) Remove(_ context.Context, _, _ string) error { return nil }

func cnRootService(t *testing.T, languages ...string) *dmapp.DomainRootService {
	t.Helper()
	repo := &cnRootRepo{}
	for i, l := range languages {
		root, err := domainmap.NewDomainRoot("ws", "root"+string(rune('a'+i)), "/repo/"+string(rune('a'+i)), l)
		if err != nil {
			t.Fatal(err)
		}
		repo.roots = append(repo.roots, root)
	}
	return dmapp.NewDomainRootService(repo)
}

func cnDependents(t *testing.T, rootSvc *dmapp.DomainRootService) dependentsResp {
	t.Helper()
	iq, ci, co, rp, rs, az, cr, vr := tbDefaults()
	h := NewTestTierBHandlers(iq, ci, &tbFakeDependents{dependents: []string{}}, co, rp, rs, az, cr, vr, nil, "", rootSvc)
	w := serveTierB(t, h, "/tools/domainmap.dependents", map[string]any{"workspace_id": "ws", "fqn": "pkg.Target"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (body: %s)", w.Code, w.Body)
	}
	var resp dependentsResp
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return resp
}

func TestDependents_EmptyAnswerCarriesTheNoticeForLanguagesThatDoNotResolveCalls(t *testing.T) {
	resp := cnDependents(t, cnRootService(t, "python", "kotlin"))
	if !strings.Contains(resp.Notice, "python (receiver, free-or-static)") || strings.Contains(resp.Notice, "kotlin") {
		t.Errorf("notice %q must name python and not kotlin", resp.Notice)
	}
	if len(resp.Dependents) != 0 {
		t.Errorf("the answer itself is unchanged, got %v", resp.Dependents)
	}
}

func TestDependents_NoNoticeWhenEveryRootLanguageResolvesOrNoRegistryIsWired(t *testing.T) {
	if n := cnDependents(t, cnRootService(t, "kotlin")).Notice; n != "" {
		t.Errorf("all-resolved workspace must get no notice, got %q", n)
	}
	if n := cnDependents(t, nil).Notice; n != "" {
		t.Errorf("no registry wired must give no notice, got %q", n)
	}
}

func TestAnswers_NoticeIsOmittedWhenEmptyAndAnalyzeKeepsTheSnapshotFields(t *testing.T) {
	for name, v := range map[string]any{
		"impact":      impactResp{Impacted: []string{"a"}},
		"analyze-all": analyzeAllResp{Results: nil},
		"dependents":  dependentsResp{Dependents: []string{"a"}},
	} {
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), "notice") {
			t.Errorf("%s: an empty notice must be omitted, got %s", name, raw)
		}
	}
	raw, err := json.Marshal(analyzeResp{Snapshot: domainmap.Snapshot{WorkspaceID: "ws", EntityCount: 7}, Notice: "n"})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["notice"] != "n" || len(got) < 3 {
		t.Errorf("analyze answer must carry the snapshot fields flat next to notice, got %s", raw)
	}
}
