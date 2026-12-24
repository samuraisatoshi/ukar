package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func runAPIKey(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: ukar-core api-key <create|list|revoke> [flags]")
		return 2
	}
	bootstrapGlobalConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pgCfg := postgres.ConfigFromEnv()
	pool, err := postgres.NewPool(ctx, pgCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "postgres connect failed: %v\n", err)
		return 1
	}
	defer pool.Close()

	svc := rbacapp.NewAPIKeyService(postgres.NewPgAPIKeyRepo(pool), nil)
	switch args[0] {
	case "create":
		return runAPIKeyCreate(ctx, svc, args[1:])
	case "list":
		return runAPIKeyList(ctx, svc)
	case "revoke":
		return runAPIKeyRevoke(ctx, svc, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown api-key subcommand %q (expected create, list, or revoke)\n", args[0])
		return 2
	}
}

func runAPIKeyCreate(ctx context.Context, svc *rbacapp.APIKeyService, args []string) int {
	fs := flag.NewFlagSet("api-key create", flag.ContinueOnError)
	name := fs.String("name", "", "human-readable key name")
	workspaces := fs.String("workspaces", "", "comma-separated workspace allowlist")
	profiles := fs.String("profiles", "", "comma-separated MCP profile allowlist")
	ttlDays := fs.Int("ttl-days", 0, "optional lifetime in days (0 = no expiry)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	issued, err := svc.Create(ctx, rbacapp.CreateAPIKeyRequest{
		Name:              *name,
		AllowedWorkspaces: splitCSV(*workspaces),
		AllowedProfiles:   splitCSV(*profiles),
		TTLDays:           *ttlDays,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "create api key failed: %v\n", err)
		return 1
	}
	out, _ := json.MarshalIndent(map[string]any{
		"id":                 issued.Record.ID,
		"name":               issued.Record.Name,
		"key_prefix":         issued.Record.KeyPrefix,
		"key":                issued.Key,
		"allowed_workspaces": issued.Record.AllowedWorkspaces,
		"allowed_profiles":   issued.Record.AllowedProfiles,
		"created_at":         issued.Record.CreatedAt,
		"expires_at":         issued.Record.ExpiresAt,
	}, "", "  ")
	fmt.Println(string(out))
	return 0
}

func runAPIKeyList(ctx context.Context, svc *rbacapp.APIKeyService) int {
	items, err := svc.List(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "list api keys failed: %v\n", err)
		return 1
	}
	out, _ := json.MarshalIndent(map[string]any{"count": len(items), "items": items}, "", "  ")
	fmt.Println(string(out))
	return 0
}

func runAPIKeyRevoke(ctx context.Context, svc *rbacapp.APIKeyService, args []string) int {
	fs := flag.NewFlagSet("api-key revoke", flag.ContinueOnError)
	id := fs.String("id", "", "api key id to revoke")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	revoked, err := svc.Revoke(ctx, *id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "revoke api key failed: %v\n", err)
		return 1
	}
	if !revoked {
		fmt.Fprintf(os.Stderr, "api key %q not found or already revoked\n", *id)
		return 1
	}
	fmt.Printf("revoked %s\n", *id)
	return 0
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
