package webui

import (
	"fmt"
	"net/http"
	"os"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"gopkg.in/yaml.v3"
)

// adoConfig holds the Azure DevOps coordinates read from ukar.yaml.

type adoConfig struct {
	Org        string
	Project    string
	Repository string
	MaxOpenPRs int
}

// branchEntry groups one card's git state for the ADO Sync page.
type branchEntry struct {
	CardID   string
	Branch   string
	Phase    kanban.GitPhase
	PRURL    string // masked: shown on hover only
	CardTitle string
	GitState kanban.GitStateSnapshot
}

// adoSyncPageData is the template context for /ui/ado-sync.
type adoSyncPageData struct {
	Config  adoConfig
	Entries []branchEntry
}

// loadADOConfig reads ADO coordinates from ukar.yaml (best-effort).
func loadADOConfig(path string) adoConfig {
	if path == "" {
		path = "config/ukar.yaml"

	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return adoConfig{}
	}
	var doc struct {
		AzureSync struct {
			Org        string `yaml:"organization"`
			Project    string `yaml:"project"`
			Repository string `yaml:"repository"`
			MaxOpenPRs int    `yaml:"maxOpenPrsPerTarget"`
		} `yaml:"azure-sync"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return adoConfig{}
	}
	return adoConfig{
		Org:        doc.AzureSync.Org,
		Project:    doc.AzureSync.Project,
		Repository: doc.AzureSync.Repository,
		MaxOpenPRs: doc.AzureSync.MaxOpenPRs,
	}
}

// prURL builds the ADO pull-request search URL for a branch (not the exact PR,
// since we don't have the PR ID without a live API call).
func prURL(cfg adoConfig, branch string) string {
	if cfg.Org == "" || cfg.Project == "" || cfg.Repository == "" {
		return ""
	}
	return fmt.Sprintf(
		"https://dev.azure.com/%s/%s/_git/%s/pullrequests?_a=active&targetRefName=refs/heads/dev",
		cfg.Org, cfg.Project, cfg.Repository,
	)
}

func (h *UIHandlers) handleADOSyncPage(w http.ResponseWriter, r *http.Request) {
	cfg := loadADOConfig(h.configYAML)

	data := adoSyncPageData{Config: cfg}

	if h.cardReader != nil {
		cards, _ := h.cardReader.ListCards(r.Context(), kanban.CardFilter{IncludeDone: false})
		for _, c := range cards {
			if c.GitPhase == kanban.GitPhaseNone || c.Branch == "" {
				continue
			}
			data.Entries = append(data.Entries, branchEntry{
				CardID:    c.ID,
				CardTitle: c.Title,
				Branch:    c.Branch,
				Phase:     c.GitPhase,
				PRURL:     prURL(cfg, c.Branch),
				GitState:  c.GitState,
			})
		}
	}

	h.render(w, "ado-sync", "ADO Sync", data)
}
