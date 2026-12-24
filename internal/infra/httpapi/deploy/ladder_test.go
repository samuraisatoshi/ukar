package deployhttp

// ladder_test.go — CD-DEPLOY-ENV-LADDER (W4): target-set só promove para o
// próximo env do corredor ativo; parity ignora envs fora do corredor.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

type fakeLadderResolver struct{ ladder deploy.PromotionLadder }

func (f fakeLadderResolver) LadderFor(_ context.Context, _ string) (deploy.PromotionLadder, error) {
	return f.ladder, nil
}

type copyRecorder struct {
	DeployManifestSvc
	copied bool
}

func (c *copyRecorder) CopyToEnv(_ context.Context, _ string, _, _ deploy.Env) (deploy.Manifest, error) {
	c.copied = true
	return deploy.Manifest{}, nil
}

func postTargetSet(t *testing.T, deps DeployDeps, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := NewDeployHandlers(deps)
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-target-set", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleManifestTargetSet(w, r)
	return w
}

func TestTargetSet_LadderEnforced(t *testing.T) {
	lad, _ := deploy.ParsePromotionLadder("dev,prod")
	rec := &copyRecorder{}
	deps := DeployDeps{Manifest: rec, Ladder: fakeLadderResolver{ladder: lad}}

	// dev→prod é o próximo do corredor — permitido
	w := postTargetSet(t, deps, `{"service":"api","env":"dev","target_env":"prod"}`)
	if w.Code != 200 || !rec.copied {
		t.Fatalf("dev→prod deveria passar: code=%d copied=%v body=%s", w.Code, rec.copied, w.Body.String())
	}

	// dev→staging fora do corredor — 422 nominal
	rec.copied = false
	w = postTargetSet(t, deps, `{"service":"api","env":"dev","target_env":"staging"}`)
	if w.Code != 422 || rec.copied {
		t.Fatalf("dev→staging deveria ser 422 sem copiar: code=%d copied=%v", w.Code, rec.copied)
	}
	if !strings.Contains(w.Body.String(), "dev→prod") {
		t.Errorf("erro deve mostrar o corredor ativo: %s", w.Body.String())
	}

	// prod é o fim do corredor — 422
	w = postTargetSet(t, deps, `{"service":"api","env":"prod","target_env":"dev"}`)
	if w.Code != 422 {
		t.Fatalf("promover a partir do fim do corredor deveria ser 422: %d", w.Code)
	}
}

func TestTargetSet_DefaultLadderWhenResolverNil(t *testing.T) {
	rec := &copyRecorder{}
	deps := DeployDeps{Manifest: rec} // Ladder nil → default dev→qa→staging→prod
	w := postTargetSet(t, deps, `{"service":"api","env":"staging","target_env":"prod"}`)
	if w.Code != 200 || !rec.copied {
		t.Fatalf("staging→prod no default deveria passar: code=%d", w.Code)
	}
	w = postTargetSet(t, deps, `{"service":"api","env":"dev","target_env":"prod"}`)
	if w.Code != 422 {
		t.Fatalf("dev→prod pulando etapas no default deveria ser 422: %d", w.Code)
	}
}

func TestPreflight_ParityScopedByLadder(t *testing.T) {
	lad, _ := deploy.ParsePromotionLadder("dev,prod")
	dev := deploy.Manifest{Service: "api", Env: deploy.EnvDev, EnvVars: []deploy.EnvVar{{Key: "A", Value: "1"}}}
	qa := deploy.Manifest{Service: "api", Env: deploy.EnvQA, EnvVars: []deploy.EnvVar{{Key: "A", Value: "1"}, {Key: "QA_ONLY", Value: "x"}}}
	deps := DeployDeps{
		Manifest: fakeParityManifestSvc{current: dev, all: []deploy.Manifest{dev, qa}},
		Ladder:   fakeLadderResolver{ladder: lad},
	}
	resp := runPreflight(t, deps)
	c, _ := findCheck(resp.Checks, "manifest-parity")
	if c.Status != "ok" {
		t.Fatalf("QA_ONLY fora do corredor não pode acusar parity: %+v", c)
	}
}

// fakeParityManifestSvc devolve um conjunto com envs fora do corredor.
type fakeParityManifestSvc struct {
	DeployManifestSvc
	current deploy.Manifest
	all     []deploy.Manifest
}

func (f fakeParityManifestSvc) Get(_ context.Context, _ string, _ deploy.Env) (deploy.Manifest, error) {
	return f.current, nil
}
func (f fakeParityManifestSvc) List(_ context.Context, _ deploy.Env) ([]deploy.Manifest, error) {
	return f.all, nil
}
func (f fakeParityManifestSvc) Validate(_ context.Context, _ string, _ deploy.Env) ([]string, error) {
	return nil, nil
}

var _ = json.Marshal // keep import balanced if unused later
