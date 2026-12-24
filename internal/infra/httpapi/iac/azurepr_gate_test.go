package iachttp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apppr "github.com/samuraisatoshi/ukar/internal/app/adopr"
	domain "github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

type noADO struct{ domain.ADOClient }

type refuseAll struct{}

func (refuseAll) Covers(string, string, string) bool { return true }
func (refuseAll) Check(context.Context, domain.GateRequest) error {
	return fmt.Errorf("%w: security surface gate: commit s has 1 blocking fails\n- critical rtdb-root-not-open at database.rules.json: new fail. Fix: Set the root .read and .write to false", domain.ErrSecurityGate)
}

type heads struct{}

func (heads) BranchHead(context.Context, string, string, string) (string, error) { return "s", nil }
func (heads) PRCommits(context.Context, string, string, int) (string, string, string, error) {
	return "s", "t", "dev", nil
}

// TestGateRefusalIs422WithTheCheckAndFix: the body lists each failed check id and its fix hint.
func TestGateRefusalIs422WithTheCheckAndFix(t *testing.T) {
	mux := http.NewServeMux()
	NewAzurePRHandlers(apppr.NewPRService(noADO{}).WithSecurityGate(refuseAll{}, heads{}), nil).Register(mux)
	for path, body := range map[string]string{
		"/tools/azure-pr-create": `{"project_id":"p","repository_id":"r","title":"t","source_branch":"feature/x","target_branch":"dev"}`,
		"/tools/azure-pr-merge":  `{"project_id":"p","repository_id":"r","pr_id":7}`,
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "rtdb-root-not-open") || !strings.Contains(rec.Body.String(), "Fix: Set the root") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}
