package deployhttp

import (
	"fmt"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

type manifestEnvVarScanReq struct {
	Service   string `json:"service"`
	Env       string `json:"env"`
	SourceDir string `json:"source_dir,omitempty"` // dir to scan for env var usage
}

type manifestEnvVarScanResp struct {
	Declared   []string `json:"declared"`
	Undeclared []string `json:"undeclared"`
	// ReadsFound counts literal env reads found in source (incl. via helper
	// indirection). DynamicReads counts non-literal keys — unanalysable.
	// Zero reads with zero dynamic = the scan saw NOTHING; Warning makes that
	// explicit so undeclared:[] is never mistaken for proof of coverage
	// (CD-ENVSCAN-HELPER-INDIRECTION — real fail-open at acme-api).
	ReadsFound   int      `json:"reads_found"`
	DynamicReads int      `json:"dynamic_reads"`
	EnvReaders   []string `json:"env_readers,omitempty"`
	Warning      string   `json:"warning,omitempty"`
}

// handleManifestEnvVarScan compares the env vars declared in the manifest
// against reads found in source code. Go sources are parsed (AST) with one
// level of helper indirection (envFloat("KEY", ...) counts); TS/PY/SH are
// line-scanned. Returns declared, undeclared, and read counters — zero reads
// is reported as a warning, never as a silent green.
func (h *DeployHandlers) handleManifestEnvVarScan(w http.ResponseWriter, r *http.Request) {
	var req manifestEnvVarScanReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}

	m, err := h.manifest(r).Get(r.Context(), req.Service, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}

	// Build set of declared env var keys from manifest.
	declared := make([]string, 0, len(m.EnvVars))
	declaredSet := map[string]bool{}
	for _, ev := range m.EnvVars {
		declared = append(declared, ev.Key)
		declaredSet[ev.Key] = true
	}

	resp := manifestEnvVarScanResp{Declared: declared, Undeclared: []string{}}
	if req.SourceDir != "" {
		scan, err := scanEnvReads(req.SourceDir)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, key := range scan.Keys {
			if !declaredSet[key] {
				resp.Undeclared = append(resp.Undeclared, key)
			}
		}
		resp.ReadsFound = scan.ReadsFound
		resp.DynamicReads = scan.DynamicReads
		resp.EnvReaders = scan.Readers
		switch {
		case scan.ReadsFound == 0 && scan.DynamicReads == 0:
			resp.Warning = "nenhuma leitura de env encontrada no source_dir — undeclared vazio NÃO comprova cobertura (dir errado? linguagem não suportada?)"
		case scan.DynamicReads > 0:
			resp.Warning = fmt.Sprintf("%d leitura(s) com chave dinâmica não-analisável — cobertura parcial", scan.DynamicReads)
		}
	} else {
		resp.Warning = "source_dir não fornecido — só as chaves declaradas foram listadas"
	}

	httputil.WriteJSON(w, http.StatusOK, resp)
}
