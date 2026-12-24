package deployhttp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeParamRegistry struct{ upserts []string }

func (f *fakeParamRegistry) UpsertConfig(_ context.Context, name, env, value string, _ bool, _, _, _ string) error {
	f.upserts = append(f.upserts, name+"/"+env+"="+value)
	return nil
}

func TestParamIngest_ApplyUpsertsPerEnvAndReportsFindings(t *testing.T) {
	reg := &fakeParamRegistry{}
	h := NewDeployHandlers(DeployDeps{
		ParamRegistryFactory: func(_ string) ParamRegistryUpserter { return reg },
	})
	body := map[string]any{
		"seeds_ts":  `{ name: "mo-d-infra-gcsBucket", value: bucketName(env, "uploads") }, { name: "mo-d-infra-logLevel", value: "info" },`,
		"params_tf": "locals {\n  parameters = {\n    mo_d_infra_loglevel = \"debug\"\n  }\n}\n",
		"envs":      []string{"dev", "prod"},
		"apply":     true,
	}
	b, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "/tools/deploy.param-ingest", strings.NewReader(string(b)))
	w := httptest.NewRecorder()
	h.handleParamIngest(w, r)
	if w.Code != 200 {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	var resp paramIngestResp
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Upserted != 4 { // 2 params × 2 envs
		t.Fatalf("upserted = %d, want 4; upserts=%v", resp.Upserted, reg.upserts)
	}
	if !contains(reg.upserts, "mo-d-infra-gcsBucket/prod=acme-api-uploads-prod") ||
		!contains(reg.upserts, "mo-d-infra-gcsBucket/dev=acme-api-dev-uploads") {
		t.Fatalf("materialização por env errada: %v", reg.upserts)
	}
	// divergência literal info×debug é finding — apply NÃO esconde
	if len(resp.Divergent) != 1 || resp.Divergent[0].Param != "mo-d-infra-logLevel" {
		t.Fatalf("divergent = %+v", resp.Divergent)
	}
	if len(resp.SeedPlan["prod"]) == 0 {
		t.Fatal("seed plan create-only deve estar no report")
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
