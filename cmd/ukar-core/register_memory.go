package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"

	appmi "github.com/samuraisatoshi/ukar/internal/app/memoryindex"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	dsmi "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
	memoryhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/memory"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	inframi "github.com/samuraisatoshi/ukar/internal/infra/memoryindex"
)

// memoryOptions holds the ports that buildMemory needs. The tests replace each one.
type memoryOptions struct {
	Roots     inframi.RootsProvider
	Home      string
	OllamaURL string
	Model     string
}

func (o memoryOptions) check() error {
	switch {
	case o.Roots == nil:
		return errors.New("memory wiring: the roots provider is nil")
	case o.Home == "":
		return errors.New("memory wiring: the user home is empty")
	case o.OllamaURL == "":
		return errors.New("memory wiring: the Ollama URL is empty")
	case o.Model == "":
		return errors.New("memory wiring: the embedding model is empty")
	}
	return nil
}

// buildMemory builds the graph of memory.audit and memory.index-rebuild. Every constructor error comes back with context.
// The embedder refuses a URL that is not local, so a remote Ollama setting makes the tools answer 403 and sends no text.
func buildMemory(opts memoryOptions) (*memoryhttp.Handlers, error) {
	if err := opts.check(); err != nil {
		return nil, err
	}
	svc, err := appmi.NewService(
		inframi.ClaudeFolders{Roots: opts.Roots, Home: opts.Home},
		inframi.OllamaEmbedder{URL: opts.OllamaURL, Model: opts.Model},
		dsmi.DefaultOptions(), dsmi.DefaultBudget())
	if err != nil {
		return nil, fmt.Errorf("memory wiring: build the service: %w", err)
	}
	handlers, err := memoryhttp.NewHandlers(svc)
	if err != nil {
		return nil, fmt.Errorf("memory wiring: build the HTTP handlers: %w", err)
	}
	return handlers, nil
}

// memoryOptionsFromDeps builds the real ports: the workspace roots of the core, the home of the user, and the Ollama server of the core.
func memoryOptionsFromDeps(deps coreDeps) (memoryOptions, error) {
	if deps.ollamaClient == nil {
		return memoryOptions{}, errors.New("memory wiring: the Ollama client is nil")
	}
	if deps.wsRepo == nil {
		return memoryOptions{}, errors.New("memory wiring: the workspace repository is nil")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return memoryOptions{}, fmt.Errorf("memory wiring: find the user home: %w", err)
	}
	model, err := infselect.ResolveRoleModel(domaininference.RoleEmbed)
	if err != nil {
		return memoryOptions{}, fmt.Errorf("memory wiring: %w", err)
	}
	return memoryOptions{
		Roots:     wsapp.NewGroupRootsResolver(deps.wsRepo),
		Home:      home,
		OllamaURL: deps.ollamaClient.BaseURL(),
		Model:     model,
	}, nil
}

// registerMemory wires POST /tools/memory.audit and POST /tools/memory.index-rebuild (CD-MEMORY-MCP-TOOL-D1).
// A build error is logged and the routes are not registered, so they answer 404.
func registerMemory(deps coreDeps, mux *http.ServeMux) {
	opts, err := memoryOptionsFromDeps(deps)
	if err == nil {
		var handlers *memoryhttp.Handlers
		if handlers, err = buildMemory(opts); err == nil {
			handlers.Register(mux)
			return
		}
	}
	deps.logger.Error("memory.audit and memory.index-rebuild are not registered", "err", err)
}
