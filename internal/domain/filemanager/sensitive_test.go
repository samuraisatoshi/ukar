package filemanager

import (
	"strings"
	"testing"
)

func TestSensitiveRule_Table(t *testing.T) {
	cases := []struct {
		name    string
		path    string
		want    string
		blocked bool
	}{
		{"env file", "/app/.env", "extension .env", true},
		{"env upper case", "/app/PROD.ENV", "extension .env", true},
		{"pem key", "/keys/server.pem", "extension .pem", true},
		{"private key name", "/home/u/.ssh/id_rsa", "file name id_rsa", true},
		{"public key name", "/home/u/.ssh/id_ed25519.pub", "file name prefix id_ed25519", true},
		{"aws credentials", "/home/u/.aws/credentials", "file name credentials", true},
		{"aws credentials backup", "/home/u/.aws/credentials.bak", "path contains .aws/credentials", true},
		{"kube config", "/home/u/.kube/config", "path contains .kube/config", true},
		{"service account", "/cfg/service-account.json", "path contains service-account", true},
		{"secrets dir", "/home/u/.secrets/state.json", "path contains .secrets/", true},
		{"markdown file", "/docs/readme.md", "", false},
		{"go file", "/src/main.go", "", false},
		{"empty path", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule, blocked := SensitiveRule(tc.path)
			if blocked != tc.blocked || rule != tc.want {
				t.Fatalf("SensitiveRule(%q) = (%q, %v), want (%q, %v)", tc.path, rule, blocked, tc.want, tc.blocked)
			}
			if got := isBlocked(tc.path); got != blocked {
				t.Fatalf("isBlocked(%q) = %v, but SensitiveRule says %v", tc.path, got, blocked)
			}
		})
	}
}

func TestSensitiveRule_RuleNeverHoldsThePath(t *testing.T) {
	paths := []string{"/very/secret/customer-x/.env", "/very/secret/customer-x/id_rsa_work", "/very/secret/customer-x/.kube/config"}
	for _, p := range paths {
		rule, blocked := SensitiveRule(p)
		if !blocked {
			t.Fatalf("SensitiveRule(%q) is not blocked", p)
		}
		if strings.Contains(rule, "customer-x") || strings.Contains(rule, "very") {
			t.Fatalf("rule %q holds a part of the path %q", rule, p)
		}
	}
}
