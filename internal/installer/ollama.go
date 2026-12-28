package installer

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// CanonicalModels are the Ollama models UKAR uses (embedding, reasoning, light).
var CanonicalModels = []string{"embeddinggemma-2:latest", "gpt-oss:20b", "llama3.2"}

const ollamaURL = "http://localhost:11434"

// InstallOllama installs the Ollama runtime and makes sure the API responds.
func InstallOllama(r Runner, pm PkgManager) (string, error) {
	if !r.LookPath("ollama") {
		out, err := installPkg(r, pm, pkgIDs{
			Brew: "ollama", Winget: "Ollama.Ollama", Choco: "ollama",
		})
		if err != nil {
			return out, fmt.Errorf(i18n.T(i18n.KeyOllamaInstallErrTemplate), err)
		}
	}
	if err := startOllama(r); err != nil {
		return "", err
	}
	return fmt.Sprintf(i18n.T(i18n.KeyOllamaActiveTemplate), ollamaURL), nil
}

// startOllama ensures the API is reachable, starting the service when needed.
func startOllama(r Runner) error {
	if ollamaResponds(2 * time.Second) {
		return nil
	}
	switch DetectOS() {
	case OSMacOS:
		_, _ = r.Run("brew", "services", "start", "ollama")
	case OSLinux:
		_, _ = r.Run("systemctl", "--user", "start", "ollama")
	}
	// Windows: the installer registers Ollama to auto-start; give it a moment.
	for i := 0; i < 10; i++ {
		if ollamaResponds(2 * time.Second) {
			return nil
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf(i18n.T(i18n.KeyOllamaNotRespondingTemplate), ollamaURL)
}

var ollamaResponds = func(timeout time.Duration) bool {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(ollamaURL + "/api/tags")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// PullModels pulls every canonical model; individual failures are reported
// but don't abort the remaining pulls.
func PullModels(r Runner) (string, error) {
	return PullModelsExcluding(r, nil)
}

// PullModelsExcluding pulls CanonicalModels except those whose name is a key
// in skip (nil/empty skip behaves exactly like PullModels). Used by the
// low-resource-host advisory (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY) to
// skip downloading gpt-oss:20b locally when the reasoning model is pinned to
// its "-cloud" counterpart instead — no point pulling ~13GB nobody will run.
func PullModelsExcluding(r Runner, skip map[string]bool) (string, error) {
	if !r.LookPath("ollama") {
		return "", errors.New(i18n.T(i18n.KeyOllamaNotInPath))
	}
	var oks, fails []string
	for _, model := range CanonicalModels {
		if skip[model] {
			continue
		}
		if _, err := r.Run("ollama", "pull", model); err != nil {
			fails = append(fails, fmt.Sprintf("%s (%v)", model, err))
			continue
		}
		oks = append(oks, model)
	}
	detail := i18n.T(i18n.KeyOllamaModelsPrefix) + strings.Join(oks, ", ")
	if len(fails) > 0 {
		return detail, fmt.Errorf(i18n.T(i18n.KeyOllamaDownloadFailedTemplate), strings.Join(fails, "; "))
	}
	return detail, nil
}

// InstalledModels lists locally available Ollama models (empty when API down).
func InstalledModels(r Runner) []string {
	if !r.LookPath("ollama") {
		return nil
	}
	out, err := r.Run("ollama", "list")
	if err != nil {
		slog.Debug("installer: ollama list failed, no installed models reported", "error", err)
		return nil
	}
	var models []string
	for i, line := range strings.Split(out, "\n") {
		if i == 0 { // header
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			models = append(models, fields[0])
		}
	}
	return models
}

// HasModel reports whether name (or name:latest) is already pulled.
func HasModel(installed []string, name string) bool {
	for _, m := range installed {
		if m == name || strings.HasPrefix(m, name+":") {
			return true
		}
	}
	return false
}
