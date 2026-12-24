package deployhttp

// env_var_scan_readers_test.go — CD-ENVSCAN-HELPER-INDIRECTION: o scanner vê
// helpers de env (indireção de 1 nível), distingue zero-reads de
// zero-undeclared e reporta chaves dinâmicas como não-analisáveis.

import (
	"os"
	"path/filepath"
	"testing"
)

func writeScanFixture(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const goHelperFixture = `package cfg

import (
	"os"
	"strconv"
)

// envFloat é o idioma real do classification-worker-go (report acme-api).
func envFloat(key string, def float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func envOr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func load() {
	_ = envFloat("AI_CONFIDENCE_THRESHOLD", 0.0)
	_ = envOr("CLASSIFIER_MODE", "strict")
	_ = os.Getenv("DIRECT_VAR")
	dyn := "RUNTIME_" + "KEY"
	_ = os.Getenv(dyn) // dinâmica — não-analisável
}
`

func TestScanEnvReads_HelperIndirection(t *testing.T) {
	dir := t.TempDir()
	writeScanFixture(t, dir, "cfg/env.go", goHelperFixture)

	res, err := scanEnvReads(dir)
	if err != nil {
		t.Fatalf("scanEnvReads: %v", err)
	}
	want := map[string]bool{"AI_CONFIDENCE_THRESHOLD": true, "CLASSIFIER_MODE": true, "DIRECT_VAR": true}
	if len(res.Keys) != len(want) {
		t.Fatalf("keys = %v, want as 3 chaves (helper + direta)", res.Keys)
	}
	for _, k := range res.Keys {
		if !want[k] {
			t.Errorf("chave inesperada %q", k)
		}
	}
	if res.ReadsFound != 3 {
		t.Errorf("ReadsFound = %d, want 3", res.ReadsFound)
	}
	if res.DynamicReads != 1 {
		t.Errorf("DynamicReads = %d, want 1 (os.Getenv(dyn) fora de helper)", res.DynamicReads)
	}
	if len(res.Readers) != 2 {
		t.Errorf("Readers = %v, want [envFloat envOr]", res.Readers)
	}
}

func TestScanEnvReads_ZeroReadsIsNotGreen(t *testing.T) {
	dir := t.TempDir()
	writeScanFixture(t, dir, "main.go", "package main\n\nfunc main() {}\n")

	res, err := scanEnvReads(dir)
	if err != nil {
		t.Fatalf("scanEnvReads: %v", err)
	}
	if res.ReadsFound != 0 || res.DynamicReads != 0 || len(res.Keys) != 0 {
		t.Fatalf("dir sem leituras deve reportar zeros explícitos; got %+v", res)
	}
}

func TestScanEnvReads_TypeScriptBracketAndDynamic(t *testing.T) {
	dir := t.TempDir()
	writeScanFixture(t, dir, "app.ts", `
const a = process.env.API_URL;
const b = process.env["BUCKET_NAME"];
const c = process.env['REGION'];
const key = prefix + "_TOKEN";
const d = process.env[key];
`)

	res, err := scanEnvReads(dir)
	if err != nil {
		t.Fatalf("scanEnvReads: %v", err)
	}
	want := map[string]bool{"API_URL": true, "BUCKET_NAME": true, "REGION": true}
	if len(res.Keys) != len(want) {
		t.Fatalf("keys = %v, want API_URL/BUCKET_NAME/REGION", res.Keys)
	}
	if res.DynamicReads != 1 {
		t.Errorf("DynamicReads = %d, want 1 (process.env[key])", res.DynamicReads)
	}
}

func TestScanEnvReads_SkipsTestFilesAndVendor(t *testing.T) {
	dir := t.TempDir()
	writeScanFixture(t, dir, "pkg/x_test.go", "package pkg\n\nimport \"os\"\n\nfunc f() { _ = os.Getenv(\"TEST_ONLY\") }\n")
	writeScanFixture(t, dir, "vendor/dep/y.go", "package dep\n\nimport \"os\"\n\nfunc g() { _ = os.Getenv(\"VENDORED\") }\n")

	res, err := scanEnvReads(dir)
	if err != nil {
		t.Fatalf("scanEnvReads: %v", err)
	}
	if len(res.Keys) != 0 {
		t.Fatalf("_test.go e vendor/ não são config de deploy; got %v", res.Keys)
	}
}
