package lsp

import "testing"

func TestLanguageFromPath_InfraExtensions(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"/repo/script.sh", "bash"},
		{"/repo/script.bash", "bash"},
		{"/repo/main.tf", "terraform"},
		{"/repo/vars.tfvars", "terraform"},
		{"/repo/config.yaml", "yaml"},
		{"/repo/config.yml", "yaml"},
		{"/repo/data.json", "json"},
		{"/repo/Cargo.toml", "toml"},
		{"/repo/Dockerfile", "dockerfile"},
		{"/repo/Dockerfile.dev", "dockerfile"},
		{"/repo/main.go", "go"},
		{"/repo/unknown.xyz", ""},
	}
	for _, tc := range cases {
		got := languageFromPath(tc.path)
		if got != tc.want {
			t.Errorf("languageFromPath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestMatchSymbol_InfraExtensions(t *testing.T) {
	cases := []struct {
		ext     string
		path    string
		line    string
		wantNil bool
		wantName string
	}{
		{".sh", "/s/start.sh", "function setup_db() {", false, "setup_db"},
		{".sh", "/s/start.sh", "run_server() {", false, "run_server"},
		{".sh", "/s/start.sh", "export UKAR_PORT=6583", false, "UKAR_PORT"},
		{".tf", "/infra/main.tf", `resource "google_run_service" "api" {`, false, "google_run_service"},
		{".tf", "/infra/main.tf", `variable "project_id" {`, false, "project_id"},
		{".yaml", "/config/app.yaml", "database:", false, "database"},
		{".yaml", "/config/app.yaml", "  indented:", true, ""},
		{"", "/repo/Dockerfile", "FROM golang:1.22", false, "FROM:golang:1.22"},
		{"", "/repo/Dockerfile", "ENV UKAR_PORT=6583", false, "ENV:UKAR_PORT=6583"},
		{"", "/repo/other", "FROM golang:1.22", true, ""},
	}
	for _, tc := range cases {
		sym := matchSymbol(tc.ext, tc.path, tc.line, 1)
		if tc.wantNil {
			if sym != nil {
				t.Errorf("matchSymbol(%q,%q) = %v, want nil", tc.ext, tc.line, sym.Name)
			}
			continue
		}
		if sym == nil {
			t.Errorf("matchSymbol(%q,%q) = nil, want name=%q", tc.ext, tc.line, tc.wantName)
			continue
		}
		if sym.Name != tc.wantName {
			t.Errorf("matchSymbol(%q,%q).Name = %q, want %q", tc.ext, tc.line, sym.Name, tc.wantName)
		}
	}
}

func TestIsSourceFile_InfraExtensions(t *testing.T) {
	trueCases := []string{
		"/repo/script.sh",
		"/repo/script.bash",
		"/repo/main.tf",
		"/repo/vars.tfvars",
		"/repo/config.yaml",
		"/repo/config.yml",
		"/repo/data.json",
		"/repo/Cargo.toml",
		"/repo/Dockerfile",
		"/repo/Dockerfile.prod",
		"/repo/main.go",
	}
	for _, p := range trueCases {
		if !isSourceFile(p) {
			t.Errorf("isSourceFile(%q) = false, want true", p)
		}
	}

	falseCases := []string{"/repo/file.unknown", "/repo/image.png"}
	for _, p := range falseCases {
		if isSourceFile(p) {
			t.Errorf("isSourceFile(%q) = true, want false", p)
		}
	}
}
