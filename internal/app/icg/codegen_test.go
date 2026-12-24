package icgapp_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// templateFakeStore embeds fakeStore and provides real in-memory template storage.
type templateFakeStore struct {
	*fakeStore
	templates map[string]icg.Template
}

func newTemplateFakeStore() *templateFakeStore {
	return &templateFakeStore{
		fakeStore: newFakeStore(),
		templates: map[string]icg.Template{},
	}
}

func (s *templateFakeStore) UpsertTemplate(_ context.Context, t icg.Template) error {
	s.templates[t.EntityType] = t
	return nil
}

func (s *templateFakeStore) GetTemplate(_ context.Context, entityType string) (icg.Template, error) {
	t, ok := s.templates[entityType]
	if !ok {
		return icg.Template{}, icg.ErrTemplateNotFound
	}
	return t, nil
}

func (s *templateFakeStore) ListTemplates(_ context.Context) ([]icg.Template, error) {
	out := make([]icg.Template, 0, len(s.templates))
	for _, t := range s.templates {
		out = append(out, t)
	}
	return out, nil
}

// compileFakeStore extends templateFakeStore with real in-memory session markers.
type compileFakeStore struct {
	*templateFakeStore
	markers map[string]icg.SessionMarker
}

func newCompileFakeStore() *compileFakeStore {
	return &compileFakeStore{
		templateFakeStore: newTemplateFakeStore(),
		markers:           map[string]icg.SessionMarker{},
	}
}

func markerKey(sessionID, env string) string { return sessionID + ":" + env }

func (s *compileFakeStore) GetSessionMarker(_ context.Context, _, sessionID, env string) (icg.SessionMarker, bool, error) {
	m, ok := s.markers[markerKey(sessionID, env)]
	return m, ok, nil
}

func (s *compileFakeStore) UpsertSessionMarker(_ context.Context, m icg.SessionMarker) error {
	s.markers[markerKey(m.SessionID, m.Env)] = m
	return nil
}

// ─── T07: codegen compile with 5+ heterogeneous nodes ────────────────────────

func TestICGCodegen_Compile(t *testing.T) {
	store := newTemplateFakeStore()
	ctx := context.Background()

	// 5 entities: 2 vpc, 1 subnet, 1 bucket, 1 service_account.
	store.addEntity(icg.Entity{ID: "vpc-1", TypeID: "vpc", Env: "dev", Name: "main-vpc"})
	store.addEntity(icg.Entity{ID: "vpc-2", TypeID: "vpc", Env: "dev", Name: "secondary-vpc"})
	store.addEntity(icg.Entity{ID: "subnet-1", TypeID: "subnet", Env: "dev", Name: "main-subnet"})
	store.addEntity(icg.Entity{ID: "bucket-1", TypeID: "bucket", Env: "dev", Name: "data-bucket"})
	store.addEntity(icg.Entity{ID: "sa-1", TypeID: "service_account", Env: "dev", Name: "deploy-sa"})

	// subnet-1 depends_on vpc-1 → vpc must appear before subnet.
	store.addEdge(icg.Edge{FromID: "subnet-1", ToID: "vpc-1", RelationType: "depends_on"})

	// Register templates for vpc and bucket; no template for subnet/service_account → TODO fallback.
	store.templates["vpc"] = icg.Template{
		EntityType:   "vpc",
		TemplateBody: `resource "google_compute_network" "{{.Name}}" { project = "{{.Env}}" }`,
	}
	store.templates["bucket"] = icg.Template{
		EntityType:   "bucket",
		TemplateBody: `resource "google_storage_bucket" "{{.Name}}" { location = "US" }`,
	}

	codegen := icgapp.NewICGCodegen(store)
	outDir := t.TempDir()
	if _, err := codegen.Compile(ctx, testWorkspaceID, "dev", outDir, nil); err != nil {
		t.Fatalf("Compile: %v", err)
	}

	vpcContent := mustReadFile(t, filepath.Join(outDir, "vpc.tf"))
	if !strings.Contains(vpcContent, "main-vpc") || !strings.Contains(vpcContent, "secondary-vpc") {
		t.Errorf("vpc.tf missing expected resources:\n%s", vpcContent)
	}
	if !strings.Contains(vpcContent, "GENERATED") {
		t.Error("vpc.tf missing GENERATED header")
	}

	bucketContent := mustReadFile(t, filepath.Join(outDir, "bucket.tf"))
	if !strings.Contains(bucketContent, "data-bucket") {
		t.Errorf("bucket.tf missing data-bucket:\n%s", bucketContent)
	}

	// subnet.tf has no registered template → TODO comment, does not abort compile.
	subnetContent := mustReadFile(t, filepath.Join(outDir, "subnet.tf"))
	if !strings.Contains(subnetContent, "TODO") {
		t.Errorf("subnet.tf should contain TODO fallback:\n%s", subnetContent)
	}

	// service_account.tf has no template → TODO comment.
	saContent := mustReadFile(t, filepath.Join(outDir, "service_account.tf"))
	if !strings.Contains(saContent, "TODO") {
		t.Errorf("service_account.tf should contain TODO fallback:\n%s", saContent)
	}
}

// TestICGCodegen_TypesFilter verifies that types=[vpc] generates only vpc.tf.
func TestICGCodegen_TypesFilter(t *testing.T) {
	store := newTemplateFakeStore()
	store.addEntity(icg.Entity{ID: "vpc-1", TypeID: "vpc", Env: "dev", Name: "main-vpc"})
	store.addEntity(icg.Entity{ID: "bucket-1", TypeID: "bucket", Env: "dev", Name: "data-bucket"})
	store.templates["vpc"] = icg.Template{
		EntityType:   "vpc",
		TemplateBody: `resource "google_compute_network" "{{.Name}}" {}`,
	}
	store.templates["bucket"] = icg.Template{
		EntityType:   "bucket",
		TemplateBody: `resource "google_storage_bucket" "{{.Name}}" {}`,
	}

	codegen := icgapp.NewICGCodegen(store)
	outDir := t.TempDir()
	result, err := codegen.Compile(context.Background(), testWorkspaceID, "dev", outDir, []string{"vpc"})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	// provider.tf is always written regardless of the types filter (it's the
	// one global file, not per-entity-type) — only vpc.tf should additionally
	// be written among the filtered types.
	if len(result.FilesWritten) != 2 {
		t.Fatalf("want 2 files (provider.tf + vpc.tf), got %v", result.FilesWritten)
	}
	foundProvider, foundVPC := false, false
	for _, f := range result.FilesWritten {
		if strings.HasSuffix(f, "provider.tf") {
			foundProvider = true
		}
		if strings.HasSuffix(f, "vpc.tf") {
			foundVPC = true
		}
	}
	if !foundProvider || !foundVPC {
		t.Errorf("want provider.tf and vpc.tf, got %v", result.FilesWritten)
	}
	if len(result.Skipped) != 1 || result.Skipped[0] != "bucket" {
		t.Errorf("want bucket skipped, got %v", result.Skipped)
	}
	// bucket.tf must not exist.
	if _, statErr := os.Stat(filepath.Join(outDir, "bucket.tf")); !os.IsNotExist(statErr) {
		t.Error("bucket.tf should not exist after types=[vpc] filter")
	}
}

// TestICGCodegen_CompilePreview verifies preview returns content without writing files.
func TestICGCodegen_CompilePreview(t *testing.T) {
	store := newTemplateFakeStore()
	store.addEntity(icg.Entity{ID: "vpc-1", TypeID: "vpc", Env: "dev", Name: "main-vpc"})
	store.addEntity(icg.Entity{ID: "bucket-1", TypeID: "bucket", Env: "dev", Name: "data-bucket"})
	store.templates["vpc"] = icg.Template{
		EntityType:   "vpc",
		TemplateBody: `resource "google_compute_network" "{{.Name}}" {}`,
	}
	store.templates["bucket"] = icg.Template{
		EntityType:   "bucket",
		TemplateBody: `resource "google_storage_bucket" "{{.Name}}" {}`,
	}

	codegen := icgapp.NewICGCodegen(store)
	outDir := t.TempDir()

	files, err := codegen.CompilePreview(context.Background(), testWorkspaceID, "dev", nil)
	if err != nil {
		t.Fatalf("CompilePreview: %v", err)
	}

	// Both types returned in the map.
	if _, ok := files["vpc.tf"]; !ok {
		t.Error("preview missing vpc.tf")
	}
	if _, ok := files["bucket.tf"]; !ok {
		t.Error("preview missing bucket.tf")
	}
	if !strings.Contains(files["vpc.tf"], "main-vpc") {
		t.Errorf("vpc.tf content missing main-vpc:\n%s", files["vpc.tf"])
	}

	// No files written to disk.
	entries, _ := os.ReadDir(outDir)
	if len(entries) != 0 {
		t.Errorf("preview should not write to disk, found %d files", len(entries))
	}

	// Preview with types filter.
	filtered, err := codegen.CompilePreview(context.Background(), testWorkspaceID, "dev", []string{"vpc"})
	if err != nil {
		t.Fatalf("CompilePreview filtered: %v", err)
	}
	if _, ok := filtered["vpc.tf"]; !ok {
		t.Error("filtered preview missing vpc.tf")
	}
	if _, ok := filtered["bucket.tf"]; ok {
		t.Error("filtered preview should not include bucket.tf")
	}
}

// TestICGCodegen_Deterministic verifies the graph hash is stable across two compiles.
func TestICGCodegen_Deterministic(t *testing.T) {
	store := newTemplateFakeStore()
	store.addEntity(icg.Entity{ID: "vpc-1", TypeID: "vpc", Env: "dev", Name: "main-vpc"})
	store.templates["vpc"] = icg.Template{
		EntityType:   "vpc",
		TemplateBody: `resource "google_compute_network" "{{.Name}}" {}`,
	}

	codegen := icgapp.NewICGCodegen(store)
	ctx := context.Background()

	files1, err := codegen.CompilePreview(ctx, testWorkspaceID, "dev", nil)
	if err != nil {
		t.Fatalf("first preview: %v", err)
	}
	files2, err := codegen.CompilePreview(ctx, testWorkspaceID, "dev", nil)
	if err != nil {
		t.Fatalf("second preview: %v", err)
	}

	// Extract hash from GENERATED header (same entity IDs → same hash).
	extractHash := func(content string) string {
		for _, line := range strings.Split(content, "\n") {
			if strings.HasPrefix(line, "# GENERATED") {
				parts := strings.Split(line, "— graph hash ")
				if len(parts) == 2 {
					return strings.TrimSpace(parts[1])
				}
			}
		}
		return ""
	}
	h1 := extractHash(files1["vpc.tf"])
	h2 := extractHash(files2["vpc.tf"])
	if h1 == "" || h1 != h2 {
		t.Errorf("hash not deterministic: %q vs %q", h1, h2)
	}
}

// TestICGCodegen_CycleDetected verifies ErrCycleDetected is returned for circular deps.
func TestICGCodegen_CycleDetected(t *testing.T) {
	store := newTemplateFakeStore()
	store.addEntity(icg.Entity{ID: "a", TypeID: "vpc", Env: "dev", Name: "a"})
	store.addEntity(icg.Entity{ID: "b", TypeID: "vpc", Env: "dev", Name: "b"})
	store.addEdge(icg.Edge{FromID: "a", ToID: "b", RelationType: "depends_on"})
	store.addEdge(icg.Edge{FromID: "b", ToID: "a", RelationType: "depends_on"})

	codegen := icgapp.NewICGCodegen(store)
	_, err := codegen.Compile(context.Background(), testWorkspaceID, "dev", t.TempDir(), nil)
	if err == nil {
		t.Fatal("want error for cycle, got nil")
	}
	if !strings.Contains(err.Error(), "cycle") {
		t.Errorf("want cycle error, got: %v", err)
	}
}

// TestICGCodegen_EmptyGraph verifies Compile returns nil with no entities.
func TestICGCodegen_EmptyGraph(t *testing.T) {
	store := newTemplateFakeStore()
	codegen := icgapp.NewICGCodegen(store)
	if _, err := codegen.Compile(context.Background(), testWorkspaceID, "dev", t.TempDir(), nil); err != nil {
		t.Fatalf("Compile on empty graph: %v", err)
	}
}

// ─── Service: CompileCodegen gate enforcement ─────────────────────────────────

func TestService_CompileCodegen_GateClosed(t *testing.T) {
	store := newCompileFakeStore()
	ctx := context.Background()
	_ = store.UpsertGate(ctx, icg.Gate{WorkspaceID: testWorkspaceID, Env: "dev", Status: icg.GateClosed, BlockedReason: "drift detected"})

	svc := icgapp.NewService(store, &fakePolicyStore{})
	_, err := svc.CompileCodegen(ctx, testWorkspaceID, "session-1", "dev", nil, t.TempDir())
	if err == nil {
		t.Fatal("want error for closed gate")
	}
	var gateErr *icgapp.ErrCodegenGateClosed
	if !errors.As(err, &gateErr) {
		t.Errorf("want *ErrCodegenGateClosed, got %T: %v", err, err)
	}
	if len(gateErr.Violations) == 0 {
		t.Error("want non-empty violations")
	}
}

func TestService_CompileCodegen_Success(t *testing.T) {
	store := newCompileFakeStore()
	ctx := context.Background()
	store.addEntity(icg.Entity{ID: "vpc-1", TypeID: "vpc", Env: "dev", Name: "main-vpc"})
	store.templates["vpc"] = icg.Template{
		EntityType:   "vpc",
		TemplateBody: `resource "google_compute_network" "{{.Name}}" {}`,
	}

	svc := icgapp.NewService(store, &fakePolicyStore{})
	// Override bypasses the session checklist.
	_ = svc.GateOverride(ctx, testWorkspaceID, "session-1", "dev", "test override")

	outDir := t.TempDir()
	result, err := svc.CompileCodegen(ctx, testWorkspaceID, "session-1", "dev", nil, outDir)
	if err != nil {
		t.Fatalf("CompileCodegen: %v", err)
	}
	if len(result.FilesWritten) == 0 {
		t.Error("want at least one file written")
	}
	found := false
	for _, f := range result.FilesWritten {
		if strings.Contains(f, "vpc.tf") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("want vpc.tf in files_written, got %v", result.FilesWritten)
	}
}

func TestService_PreviewCodegen(t *testing.T) {
	store := newCompileFakeStore()
	store.addEntity(icg.Entity{ID: "vpc-1", TypeID: "vpc", Env: "dev", Name: "main-vpc"})
	store.templates["vpc"] = icg.Template{
		EntityType:   "vpc",
		TemplateBody: `resource "google_compute_network" "{{.Name}}" {}`,
	}

	svc := icgapp.NewService(store, &fakePolicyStore{})
	files, err := svc.PreviewCodegen(context.Background(), testWorkspaceID, "dev", nil)
	if err != nil {
		t.Fatalf("PreviewCodegen: %v", err)
	}
	if _, ok := files["vpc.tf"]; !ok {
		t.Error("preview missing vpc.tf")
	}
}

// ─── T12: template service register + render + ErrTemplateNotFound ────────────

func TestTemplateService_RegisterAndList(t *testing.T) {
	store := newTemplateFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	ctx := context.Background()

	tmpl, err := svc.RegisterTemplate(ctx, "bucket", `resource "google_storage_bucket" "{{.Name}}" {}`, "GCS bucket")
	if err != nil {
		t.Fatalf("RegisterTemplate: %v", err)
	}
	if tmpl.EntityType != "bucket" {
		t.Errorf("want entity_type=bucket, got %q", tmpl.EntityType)
	}

	list, err := svc.ListTemplates(ctx)
	if err != nil {
		t.Fatalf("ListTemplates: %v", err)
	}
	if len(list) != 1 || list[0].EntityType != "bucket" {
		t.Errorf("want 1 template for bucket, got %v", list)
	}
}

func TestTemplateService_RenderTemplate(t *testing.T) {
	store := newTemplateFakeStore()
	store.templates["vpc"] = icg.Template{
		EntityType:   "vpc",
		TemplateBody: `resource "google_compute_network" "{{.Name}}" {}`,
	}
	store.addEntity(icg.Entity{ID: "vpc-1", TypeID: "vpc", Env: "dev", Name: "main-vpc"})

	svc := icgapp.NewService(store, &fakePolicyStore{})
	output, err := svc.RenderTemplate(context.Background(), testWorkspaceID, "vpc", "dev")
	if err != nil {
		t.Fatalf("RenderTemplate: %v", err)
	}
	if !strings.Contains(output, "main-vpc") {
		t.Errorf("want main-vpc in output, got:\n%s", output)
	}
}

func TestTemplateService_RenderTemplate_NotFound(t *testing.T) {
	store := newTemplateFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})

	_, err := svc.RenderTemplate(context.Background(), testWorkspaceID, "nonexistent", "dev")
	if !errors.Is(err, icg.ErrTemplateNotFound) {
		t.Errorf("want ErrTemplateNotFound, got %v", err)
	}
}

func TestTemplateService_InvalidSyntax(t *testing.T) {
	store := newTemplateFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})

	_, err := svc.RegisterTemplate(context.Background(), "vpc", `{{ if .Unclosed`, "")
	if err == nil {
		t.Fatal("want error for invalid template syntax, got nil")
	}
}

// ─── CD-ICG-CODEGEN-PROJECT-FROM-PROVIDER: project_id comes from the
// provider, not hardcoded per resource ────────────────────────────────────

// bucketTemplateBody mirrors config/icg-templates/bucket.tf.tmpl's real
// conditional project block (not a simplified fake) — these two tests exist
// specifically to catch a regression in that exact pattern.
const bucketTemplateBody = `resource "google_storage_bucket" "{{.Name}}" {
  name     = "{{.Name}}"
  location = "{{if .Meta.location}}{{.Meta.location}}{{else}}US{{end}}"
{{if .Meta.project}}  project  = "{{.Meta.project}}"
{{end}}
}
`

func TestICGCodegen_Compile_EmitsProviderTFAndOmitsProjectByDefault(t *testing.T) {
	store := newTemplateFakeStore()
	store.addEntity(icg.Entity{ID: "bucket-1", TypeID: "bucket", Env: "ukar-error-reporting", Name: "ukar-reports"})
	store.templates["bucket"] = icg.Template{EntityType: "bucket", TemplateBody: bucketTemplateBody}

	codegen := icgapp.NewICGCodegen(store)
	outDir := t.TempDir()
	if _, err := codegen.Compile(context.Background(), testWorkspaceID, "ukar-error-reporting", outDir, nil); err != nil {
		t.Fatalf("Compile: %v", err)
	}

	providerContent := mustReadFile(t, filepath.Join(outDir, "provider.tf"))
	if !strings.Contains(providerContent, `variable "gcp_project_id"`) {
		t.Errorf("provider.tf missing gcp_project_id variable:\n%s", providerContent)
	}
	if !strings.Contains(providerContent, `provider "google"`) || !strings.Contains(providerContent, "var.gcp_project_id") {
		t.Errorf("provider.tf missing google provider wired to the variable:\n%s", providerContent)
	}

	bucketContent := mustReadFile(t, filepath.Join(outDir, "bucket.tf"))
	if strings.Contains(bucketContent, "project") {
		t.Errorf("bucket.tf should omit project entirely when Meta.project is unset, got:\n%s", bucketContent)
	}
	if strings.Contains(bucketContent, "ukar-error-reporting") {
		t.Errorf("bucket.tf must never fall back to the ICG env name as a GCP project id:\n%s", bucketContent)
	}
}

func TestICGCodegen_Compile_MetaProjectOverridesProvider(t *testing.T) {
	store := newTemplateFakeStore()
	store.addEntity(icg.Entity{
		ID: "bucket-1", TypeID: "bucket", Env: "ukar-error-reporting", Name: "ukar-reports",
		Metadata: []byte(`{"project":"some-other-gcp-project"}`),
	})
	store.templates["bucket"] = icg.Template{EntityType: "bucket", TemplateBody: bucketTemplateBody}

	codegen := icgapp.NewICGCodegen(store)
	outDir := t.TempDir()
	if _, err := codegen.Compile(context.Background(), testWorkspaceID, "ukar-error-reporting", outDir, nil); err != nil {
		t.Fatalf("Compile: %v", err)
	}

	bucketContent := mustReadFile(t, filepath.Join(outDir, "bucket.tf"))
	if !strings.Contains(bucketContent, `project  = "some-other-gcp-project"`) {
		t.Errorf("bucket.tf should honor an explicit Meta.project override, got:\n%s", bucketContent)
	}
}

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("mustReadFile %s: %v", path, err)
	}
	return string(data)
}
