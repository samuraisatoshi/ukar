package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type stateBootstrapReq struct {
	WorkspaceDir   string `json:"workspace_dir"`
	Backend        string `json:"backend"` // "gcs" | "azurerm"
	Bucket         string `json:"bucket,omitempty"`
	Prefix         string `json:"prefix,omitempty"`
	Container      string `json:"container,omitempty"`
	ResourceGroup  string `json:"resource_group,omitempty"`
	StorageAccount string `json:"storage_account,omitempty"`
}

type stateBootstrapResp struct {
	Bootstrapped bool   `json:"bootstrapped"`
	Path         string `json:"path"`
	Detail       string `json:"detail"`
}

// handleStateBootstrap generates a Terraform backend config file in
// <workspace_dir>/terraform/backend.tf for GCS or AzureRM backends.
func (h *IaCHandlers) handleStateBootstrap(w http.ResponseWriter, r *http.Request) {
	var req stateBootstrapReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}
	backend := strings.ToLower(strings.TrimSpace(req.Backend))
	if backend != "gcs" && backend != "azurerm" {
		httputil.WriteError(w, http.StatusBadRequest, `backend must be "gcs" or "azurerm"`)
		return
	}

	hcl, err := renderBackendHCL(req, backend)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	tfDir := filepath.Join(req.WorkspaceDir, "terraform")
	if err := os.MkdirAll(tfDir, 0o750); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("mkdir terraform: %v", err))
		return
	}
	destPath := filepath.Join(tfDir, "backend.tf")
	if err := os.WriteFile(destPath, []byte(hcl), 0o600); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("write backend.tf: %v", err))
		return
	}

	rel, _ := filepath.Rel(req.WorkspaceDir, destPath)
	httputil.WriteJSON(w, http.StatusOK, stateBootstrapResp{
		Bootstrapped: true,
		Path:         rel,
		Detail:       fmt.Sprintf("%s backend config written to %s", backend, rel),
	})
}

func renderBackendHCL(req stateBootstrapReq, backend string) (string, error) {
	switch backend {
	case "gcs":
		bucket := req.Bucket
		if bucket == "" {
			bucket = "tf-state"
		}
		prefix := req.Prefix
		if prefix == "" {
			prefix = "terraform/state"
		}
		return fmt.Sprintf(`terraform {
  backend "gcs" {
    bucket = %q
    prefix = %q
  }
}
`, bucket, prefix), nil

	case "azurerm":
		rg := req.ResourceGroup
		if rg == "" {
			rg = "tf-state-rg"
		}
		sa := req.StorageAccount
		if sa == "" {
			sa = "tfstatestorage"
		}
		container := req.Container
		if container == "" {
			container = "tfstate"
		}
		return fmt.Sprintf(`terraform {
  backend "azurerm" {
    resource_group_name  = %q
    storage_account_name = %q
    container_name       = %q
    key                  = "terraform.tfstate"
  }
}
`, rg, sa, container), nil
	}
	return "", fmt.Errorf("unsupported backend: %q", backend)
}
