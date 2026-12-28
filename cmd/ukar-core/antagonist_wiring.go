package main

import (
	"os"
	"strings"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/claudecli"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/magnitude"
	ollamainfra "github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

// buildAntagonistService wires the cross-vendor antagonist pool using configured
// local zero-key providers (Magnitude, Ollama), any declarative provider in
// ai-providers.yaml (Grok Bot/Build, Ollama Cloud, OpenCode, Antigravity/Gemini),
// and claude-cli when present.
func buildAntagonistService() *kbapp.AntagonistService {
	var backends []kbapp.AntagonistBackend
	if strings.TrimSpace(os.Getenv("MAGNITUDE_URL")) != "" {
		magModel := strings.TrimSpace(os.Getenv("MAGNITUDE_REASONING_MODEL"))
		if magModel == "" {
			magModel = strings.TrimSpace(os.Getenv("MAGNITUDE_MODEL"))
		}
		backends = append(backends, kbapp.AntagonistBackend{
			Vendor:    kbapp.VendorMagnitude,
			Model:     magModel,
			Inference: magnitude.NewReasoningInference(magnitude.NewClient()),
		})
	}
	if strings.TrimSpace(os.Getenv("OLLAMA_URL")) != "" {
		ollamaModel := strings.TrimSpace(os.Getenv("UKAR_ANTAGONIST_OLLAMA_MODEL"))
		if ollamaModel == "" {
			ollamaModel = strings.TrimSpace(os.Getenv("OLLAMA_REASONING_MODEL"))
		}
		if ollamaModel == "" {
			ollamaModel = strings.TrimSpace(os.Getenv("OLLAMA_SIMPLE_MODEL"))
		}
		if ollamaModel == "" {
			ollamaModel, _ = infselect.ResolveRoleModel(domaininference.RoleAntagonist)
		}
		if ollamaModel != "" {
			backends = append(backends, kbapp.AntagonistBackend{
				Vendor:    kbapp.VendorOllama,
				Model:     ollamaModel,
				Inference: ollamainfra.NewLocalInferenceForModelNoThink(ollamainfra.NewClient(), ollamaModel),
			})
		}
	}
	if rr, err := infselect.ResolveRole(domaininference.RoleAntagonist); err == nil {
		kind := strings.ToLower(strings.TrimSpace(rr.Provider.Kind))
		if kind != domaininference.ProviderOllama && !(kind == domaininference.ProviderOpenAICompat && strings.EqualFold(rr.ProviderName, "magnitude")) {
			backends = append(backends, kbapp.AntagonistBackend{
				Vendor:    kbapp.NormalizeVendor(rr.ProviderName),
				Model:     rr.Model,
				Inference: infselect.BuildAdapterForRole(rr),
			})
		}
	}
	if claudecli.Available() {
		backends = append(backends, kbapp.AntagonistBackend{
			Vendor:    kbapp.VendorAnthropic,
			Model:     kbapp.AntagonistModel,
			Inference: claudecli.AntagonistInference(),
		})
	}
	return kbapp.NewMultiProviderAntagonistService(backends...)
}
