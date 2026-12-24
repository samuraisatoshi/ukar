package webui

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"

	"regexp"
	"strings"
	"testing"
)

// Install-facts guard (CD-WEBUI-GUIDES-STALE-INSTALL-FACTS). The embedded guides ship inside every
// ukar-core build, so a release version, a dependency label or a fix command written into them goes
// stale the moment the installer or the registry moves. These tests pin the guides to the commands that
// self-resolve the version and to the installer sources that own the labels and fix commands.

const (
	quickGuide = "quick-setup-guide.html"
	fullGuide  = "full-detailed-guide.html"

	// Each quick-guide language has three OS download blocks (Windows, macOS, Linux).
	downloadBlocks = 6

	installerDepsSource   = "../../installer/deps.go"
	installerCatalogEN    = "../../installer/i18n/catalog_en_us.go"
	macFixCommand         = "brew install postgresql@17 pgvector"
	macServiceStart       = "brew services start postgresql@17"
	macServiceStopOld     = "brew services stop postgresql@16"
	aptFixGuideText       = "sudo apt install postgresql-&lt;"
	aptFixInstallerFormat = "sudo apt install postgresql-%s-pgvector"
	wedgedMigrationLog    = "no migration found for version 0"
)

func embeddedGuide(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(guidesSub(), name)
	if err != nil {
		t.Fatalf("read embedded guide %s: %v", name, err)
	}
	return string(b)
}

func sourceFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read installer source %s (the guide is pinned to it): %v", path, err)
	}
	return string(b)
}

func requireCount(t *testing.T, doc, needle string, want int) {
	t.Helper()
	if got := strings.Count(doc, needle); got != want {
		t.Errorf("occurrences of %q = %d, want %d", needle, got, want)
	}
}

func TestGuidesInstall_DownloadCommandsResolveTheVersion(t *testing.T) {
	quick := embeddedGuide(t, quickGuide)

	hardcoded := regexp.MustCompile(`--version=["']?v?[0-9]|ukar-v[0-9]+\.[0-9]+\.[0-9]+-`)
	if loc := hardcoded.FindStringIndex(quick); loc != nil {
		t.Errorf("quick guide hard-codes a release version in a download command: %q", quick[loc[0]:loc[1]])
	}

	requireCount(t, quick, `--version="$VERSION"`, downloadBlocks)
	requireCount(t, quick, `ukar-$VERSION-`, downloadBlocks)
	requireCount(t, quick, `--limit=1`, downloadBlocks)
	// gcloud prints the bare version for value(name); basename(name) mangles it, so only value(name) is allowed.
	requireCount(t, quick, `--format='value(name)'`, 4)
	requireCount(t, quick, `--format="value(name)"`, 2)
	requireCount(t, quick, `basename(name)`, 0)
}

func TestGuidesInstall_SampleListingIsLabelledAsAnExample(t *testing.T) {
	quick := embeddedGuide(t, quickGuide)

	for _, stale := range []string{"No momento em que este guia foi escrito", "At the time this guide was written"} {
		requireCount(t, quick, stale, 0)
	}
	requireCount(t, quick, "Exemplo de saída", 3)
	requireCount(t, quick, "Example output", 3)
}

func TestGuidesInstall_DependencyLabelFollowsTheInstaller(t *testing.T) {
	label := regexp.MustCompile(`Key:\s+DepPostgres,\s*\n\s*Name:\s+"([^"]+)"`).FindStringSubmatch(sourceFile(t, installerDepsSource))
	if label == nil {
		t.Fatalf("DepPostgres entry with a Name not found in %s", installerDepsSource)
	}
	name := label[1]

	quick := embeddedGuide(t, quickGuide)
	requireCount(t, quick, "[x] "+name+" <", 2)
	requireCount(t, quick, "Instalar "+name+"<", 1)
	requireCount(t, quick, "Install "+name+"<", 1)

	for _, g := range []string{quickGuide, fullGuide} {
		doc := embeddedGuide(t, g)
		requireCount(t, doc, "PostgreSQL 16", 0)
		requireCount(t, doc, "Postgres 16", 0)
	}
}

func TestGuidesInstall_TroubleshootingCoversPgvectorAndWedgedMigration(t *testing.T) {
	quick := embeddedGuide(t, quickGuide)
	for _, needle := range []string{macFixCommand, macServiceStart, macServiceStopOld, aptFixGuideText, wedgedMigrationLog} {
		requireCount(t, quick, needle, 2) // Portuguese and English
	}

	// The guide repeats what the installer itself prints: if the installer's fix changes, the guide must follow.
	catalog := sourceFile(t, installerCatalogEN)
	for _, owned := range []string{macFixCommand, macServiceStart, aptFixInstallerFormat} {
		if !strings.Contains(catalog, owned) {
			t.Errorf("installer catalog no longer contains %q: update the guides' troubleshooting callout", owned)
		}
	}
}

func TestGuidesInstall_ServedPagesRenderTheCurrentFacts(t *testing.T) {
	mux := http.NewServeMux()
	registerGuides(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	fetch := func(path string) string {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200; body: %s", path, resp.StatusCode, body)
		}
		return string(body)
	}

	quick := fetch("/web/guides/" + quickGuide)
	for _, needle := range []string{"VERSION=$(gcloud artifacts versions list", "$VERSION = gcloud artifacts versions list", wedgedMigrationLog} {
		if !strings.Contains(quick, needle) {
			t.Errorf("served quick guide is missing %q", needle)
		}
	}
	if full := fetch("/web/guides/" + fullGuide); !strings.Contains(full, "PostgreSQL · <b>pgvector</b>") {
		t.Errorf("served full guide does not show the version-agnostic PostgreSQL pill")
	}
}
