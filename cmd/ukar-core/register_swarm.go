package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"

	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/infra/mcpgateway"
	mcpcatalog "github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
	"github.com/samuraisatoshi/ukar/internal/infra/swarmacp"
	"github.com/samuraisatoshi/ukar/internal/infra/swarmcli"
	"github.com/samuraisatoshi/ukar/internal/infra/swarmremote"
)

// buildSwarmRuntimeRouter wires OpenCode (default), Grok Build ACP, headless CLI,
// and Grok Cloud remote drivers behind one RuntimeRouter plus the bounded
// LocalPoolSemaphore and Streamable HTTP MCP gateway (CD-SWARM-08..10, 12..13).
func buildSwarmRuntimeRouter(
	mux *http.ServeMux,
	coreURL string,
	workspaceID string,
	opencodeStarter swarmapp.OpenCodeServerStarter,
	opencodeNotifier swarmapp.RunCompletionNotifier,
	opencodeSessions swarmapp.WorkerSessions,
	emitter swarm.SwarmEmitter,
	mcpCatalog *mcpcatalog.Catalog,
	mcpPolicy *apppolicy.Service,
) (*swarmapp.RuntimeRouter, *swarmapp.LocalPoolSemaphore) {
	maxLocal := swarmapp.DefaultLocalPoolLimit
	if raw := strings.TrimSpace(os.Getenv("UKAR_SWARM_MAX_LOCAL")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			maxLocal = n
		}
	}
	localSem := swarmapp.NewLocalPoolSemaphore(maxLocal)

	botTokens := rbacapp.NewBotTokenService(nil)
	gw := mcpgateway.NewGateway(botTokens, func(ctx context.Context, ws, toolName string, args json.RawMessage) (json.RawMessage, error) {
		body := args
		if len(body) == 0 {
			body = json.RawMessage("{}")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "/tools/"+toolName, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Ukar-Workspace", ws)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		res := rec.Result()
		defer res.Body.Close()
		out, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if res.StatusCode >= 400 {
			return nil, fmt.Errorf("tool %s failed (%d): %s", toolName, res.StatusCode, strings.TrimSpace(string(out)))
		}
		return json.RawMessage(out), nil
	})
	if mcpCatalog != nil {
		gw.SetCatalog(mcpCatalog)
	}
	if mcpPolicy != nil {
		gw.SetPolicy(mcpPolicy)
	}
	gw.Register(mux)

	router := swarmapp.NewRuntimeRouter(swarm.RuntimeOpenCode)
	ocSup := swarmapp.NewOpenCodeSupervisorAdapter(opencodeStarter, opencodeNotifier)
	router.RegisterDriver(swarmapp.RuntimeDriver{
		Kind:       swarm.RuntimeOpenCode,
		Supervisor: ocSup,
		Sessions:   opencodeSessions,
	})

	acpSup := swarmacp.NewSupervisor(swarmacp.SupervisorConfig{
		Binary:      strings.TrimSpace(os.Getenv("UKAR_GROK_BINARY")),
		Transport:   strings.TrimSpace(os.Getenv("UKAR_ACP_TRANSPORT")),
		CoreURL:     coreURL,
		WorkspaceID: workspaceID,
	})
	acpSessions := swarmacp.NewWorkerSessions(swarmacp.WorkerSessionsConfig{
		Supervisor:     acpSup,
		Emitter:        emitter,
		CoreURL:        coreURL,
		WorkspaceID:    workspaceID,
		WorkerContract: cardtaskdomain.WorkerContractHeader,
	})
	router.RegisterDriver(swarmapp.RuntimeDriver{
		Kind:       swarm.RuntimeACP,
		Supervisor: acpSup,
		Sessions:   acpSessions,
	})

	cliSessions := swarmcli.NewCLIWorkerSessions(swarmcli.Config{
		Endpoints: swarmcli.LocalEndpointConfig{
			MagnitudeURL: strings.TrimSpace(os.Getenv("MAGNITUDE_URL")),
			OllamaURL:    strings.TrimSpace(os.Getenv("OLLAMA_URL")),
			CoreURL:      coreURL,
			WorkspaceID:  workspaceID,
		},
		Emitter:        emitter,
		Semaphore:      localSem,
		WorkerContract: cardtaskdomain.WorkerContractHeader,
	})
	router.RegisterDriver(swarmapp.RuntimeDriver{
		Kind:     swarm.RuntimeCLI,
		Sessions: cliSessions,
	})

	remoteSessions := swarmremote.NewRemoteWorkerSessions(swarmremote.Config{
		Client:         swarmremote.NewGrokCloudCLIClient(strings.TrimSpace(os.Getenv("UKAR_GROK_BINARY")), nil),
		Tokens:         botTokens,
		Emitter:        emitter,
		GatewayURL:     coreURL,
		WorkspaceID:    workspaceID,
		WorkerContract: cardtaskdomain.WorkerContractHeader,
	})
	router.RegisterDriver(swarmapp.RuntimeDriver{
		Kind:     swarm.RuntimeRemote,
		Sessions: remoteSessions,
	})

	return router, localSem
}
