package extractor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Synthetic fixtures for CD-DOMAINMAP-SECURITY-ROLES. No real project code.
const secRoleGoFixture = `package api

import (
	"context"
	"database/sql"
	"net/http"

	secretmanager "cloud.google.com/go/secretmanager/apiv1"
	firebase "firebase.google.com/go/v4"
)

type Store struct{ db *sql.DB }

func (s *Store) Find(ctx context.Context, id string) error {
	_, err := s.db.QueryContext(ctx, "SELECT 1 WHERE $1 <> ''", id)
	return err
}

func GetItem(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func RequireAuth(next http.Handler) http.Handler {
	return next
}

func LogRequests(next http.Handler) http.Handler {
	return next
}

func ReadKey(ctx context.Context, c *secretmanager.Client) {
	_, _ = c.AccessSecretVersion(ctx, nil)
}

func InitAdmin(ctx context.Context) {
	_, _ = firebase.NewApp(ctx, nil)
}

func Plain() int { return 1 }
`

const secRoleTSFixture = `import express from 'express';
import { initializeApp } from 'firebase-admin/app';
import { getFirestore } from 'firebase-admin/firestore';

const app = express();

export function verifyToken(req: any, res: any, next: any) {
  next();
}

export function registerRoutes() {
  app.get('/items', (req: any, res: any) => res.send('ok'));
}

export function boot() {
  initializeApp();
}

export function loadItem(id: string) {
  return getFirestore().collection('items').doc(id).get();
}
`

// secRoleGoAliasFixture imports net/http with an alias.
const secRoleGoAliasFixture = `package api

import nethttp "net/http"

func AliasHandler(w nethttp.ResponseWriter, r *nethttp.Request) {}

func VerifySession(next nethttp.Handler) nethttp.Handler { return next }
`

// clientOnlyTSFixture uses the client SDK. Its initializeApp is not an admin init.
const clientOnlyTSFixture = `import { initializeApp } from 'firebase/app';

export function bootClient() {
  initializeApp({});
}
`

func TestSecRoleTagsOnRealExtractors(t *testing.T) {
	rules, err := dmapp.DefaultSecRoleRules()
	if err != nil {
		t.Fatalf("rules: %v", err)
	}
	goRoot := writeFixture(t, map[string]string{"go.mod": "module example.com/api\n\ngo 1.22\n", "api.go": secRoleGoFixture, "alias.go": secRoleGoAliasFixture})
	tsRoot := writeFixture(t, map[string]string{"server.ts": secRoleTSFixture, "client.ts": clientOnlyTSFixture})

	got := map[string]bool{}
	for root, ex := range map[string]domainmap.Extractor{goRoot: NewGoExtractor(), tsRoot: NewTSTSExtractor()} {
		res, err := ex.Extract(context.Background(), domainmap.ExtractOptions{Root: root, WorkspaceID: "WS", Mode: domainmap.ExtractModeSyntax})
		if err != nil {
			t.Fatalf("extract %s: %v", root, err)
		}
		for file := range filesOf(res.Entities) {
			src, err := os.ReadFile(absIn(root, file))
			if err != nil {
				t.Fatalf("read %s: %v", file, err)
			}
			tag := rules.TagFile(file, src, res.Entities)
			if tag.Unplaced != 0 {
				t.Errorf("%s: %d matches have no entity span", file, tag.Unplaced)
			}
			for _, r := range tag.Roles {
				got[shortName(r.FQN)+" "+r.RuleID] = true
			}
		}
	}
	want := []string{
		"Find go-database-sql/db_access",
		"GetItem go-net-http/http_handler",
		"RequireAuth go-net-http/auth_middleware",
		"ReadKey go-secret-manager/secret_read",
		"InitAdmin go-firebase-admin/admin_sdk_init",
		"AliasHandler go-net-http/http_handler",
		"VerifySession go-net-http/auth_middleware",
		"verifyToken express/auth_middleware",
		"registerRoutes express/http_handler",
		"boot firebase-admin-node/admin_sdk_init",
		"loadItem firebase-admin-node/db_access",
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing tag %q", w)
		}
		delete(got, w)
	}
	for extra := range got {
		t.Errorf("unexpected tag %q (LogRequests, Plain and the client SDK must get none)", extra)
	}
}

func writeFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return root
}

func filesOf(ents []domainmap.CodeEntity) map[string]bool {
	out := map[string]bool{}
	for _, e := range ents {
		if strings.HasSuffix(e.File, ".go") || strings.HasSuffix(e.File, ".ts") {
			out[e.File] = true
		}
	}
	return out
}

func absIn(root, file string) string {
	if filepath.IsAbs(file) {
		return file
	}
	return filepath.Join(root, file)
}

// shortName gives the last segment of an FQN, so the test does not depend on the FQN form of each extractor.
func shortName(fqn string) string {
	parts := strings.FieldsFunc(fqn, func(r rune) bool { return r == '.' || r == '/' || r == ':' || r == '#' })
	return parts[len(parts)-1]
}
