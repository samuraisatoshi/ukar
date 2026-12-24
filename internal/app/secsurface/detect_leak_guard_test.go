package secsurfaceapp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

type leakMemTree struct {
	files map[string][]byte
}

func (m leakMemTree) ResolveCommit(_ context.Context, rev string) (string, error) { return rev, nil }
func (m leakMemTree) ListFiles(_ context.Context, _ string) (secsurface.TreeListing, error) {
	var out secsurface.TreeListing
	for p, b := range m.files {
		out.Files = append(out.Files, secsurface.TreeFile{Path: p, Size: int64(len(b))})
	}
	return out, nil
}
func (m leakMemTree) ReadFile(_ context.Context, f secsurface.TreeFile) ([]byte, error) {
	return m.files[f.Path], nil
}

func TestLeakGuardSecrets(t *testing.T) {
	fakeAWS := "AKIA" + "9876543210ZYXWVU"
	fakeGH := "ghp_" + "1234567890abcdefghij1234"
	fakePEM := "-----BEGIN " + "RSA PRIVATE KEY-----"
	tree := leakMemTree{files: map[string][]byte{
		"a.go": []byte("k := \"" + fakeAWS + "\"\nt := \"" + fakeGH + "\"\np := \"" + fakePEM + "\"\n"),
		"b.go": []byte("ok := \"" + fakeAWS + "\" // hygiene:synthetic-test-fixture\n"),
		"c.go": []byte("doc := \"placeholder " + fakeGH + "\"\n"),
	}}
	listing, _ := tree.ListFiles(context.Background(), "HEAD")
	det := &leakGuardDetector{tree: tree, files: listing.Files}
	res := det.Detect(context.Background(), secsurface.Target{}, secsurface.Check{
		ID:       "no-hardcoded-secrets",
		Detector: secsurface.Detector{Kind: secsurface.DetectorLeakGuard, Params: map[string]string{"category": "secrets"}},
	})
	if res.Err != nil {
		t.Fatalf("unexpected err: %v", res.Err)
	}
	o := res.Outcomes[0]
	if o.Verdict != secsurface.VerdictFail || len(o.Evidence) != 3 {
		t.Fatalf("want fail with 3 findings, got %+v", o)
	}
	joined := strings.Join(o.Evidence, "\n")
	for _, secret := range []string{fakeAWS, fakeGH, fakePEM} {
		if strings.Contains(joined, secret) {
			t.Errorf("evidence leaked secret value: %s", joined)
		}
	}
}

func TestLeakGuardTailscaleAndLocalPaths(t *testing.T) {
	realHost := "myhost." + "privnet" + ".ts" + ".net"
	realIP := "100." + "76.115.10"
	realUserPath := "/Users/" + "jdoe/project"
	tree := leakMemTree{files: map[string][]byte{
		"bad.md":  []byte(realHost + "\n" + realIP + "\n" + realUserPath + "\n"),
		"good.md": []byte("example.ts.net\n100.64.0.10\n/Users/dev/app\n/home/alice/repo\n/Users/.../repo\n"),
		"bin.png": []byte(realHost + "\x00" + realIP),
	}}
	listing, _ := tree.ListFiles(context.Background(), "HEAD")
	det := &leakGuardDetector{tree: tree, files: listing.Files}

	tsRes := det.Detect(context.Background(), secsurface.Target{}, secsurface.Check{
		ID:       "no-tailscale-host-or-ip-leak",
		Detector: secsurface.Detector{Kind: secsurface.DetectorLeakGuard, Params: map[string]string{"category": "tailscale"}},
	})
	if tsRes.Outcomes[0].Verdict != secsurface.VerdictFail || len(tsRes.Outcomes[0].Evidence) != 2 {
		t.Fatalf("tailscale: want fail with 2 findings, got %+v", tsRes.Outcomes[0])
	}
	if strings.Contains(strings.Join(tsRes.Outcomes[0].Evidence, "\n"), realHost) || strings.Contains(strings.Join(tsRes.Outcomes[0].Evidence, "\n"), realIP) {
		t.Fatalf("tailscale evidence must not echo host or IP: %+v", tsRes.Outcomes[0].Evidence)
	}

	pathRes := det.Detect(context.Background(), secsurface.Target{}, secsurface.Check{
		ID:       "no-local-user-path-leak",
		Detector: secsurface.Detector{Kind: secsurface.DetectorLeakGuard, Params: map[string]string{"category": "local_paths"}},
	})
	if pathRes.Outcomes[0].Verdict != secsurface.VerdictFail || len(pathRes.Outcomes[0].Evidence) != 1 {
		t.Fatalf("local_paths: want fail with 1 finding, got %+v", pathRes.Outcomes[0])
	}
}

func TestLeakGuardCleanPass(t *testing.T) {
	tree := leakMemTree{files: map[string][]byte{
		"ok.md": []byte("host: example.ts.net\nip: 100.64.0.10\npath: /Users/dev/repo\n"),
	}}
	listing, _ := tree.ListFiles(context.Background(), "HEAD")
	det := &leakGuardDetector{tree: tree, files: listing.Files}
	for _, cat := range []string{"secrets", "tailscale", "local_paths"} {
		res := det.Detect(context.Background(), secsurface.Target{}, secsurface.Check{
			ID:       "c-" + cat,
			Detector: secsurface.Detector{Kind: secsurface.DetectorLeakGuard, Params: map[string]string{"category": cat}},
		})
		if res.Outcomes[0].Verdict != secsurface.VerdictPass {
			t.Errorf("%s: want pass, got %+v", cat, res.Outcomes[0])
		}
	}
}

type trackedFSTree struct{ root string }

func (f trackedFSTree) ResolveCommit(_ context.Context, rev string) (string, error) { return rev, nil }
func (f trackedFSTree) ListFiles(_ context.Context, _ string) (secsurface.TreeListing, error) {
	out, err := exec.Command("git", "-C", f.root, "ls-files", "-z").Output()
	if err != nil {
		return secsurface.TreeListing{}, err
	}
	var listing secsurface.TreeListing
	for _, p := range strings.Split(string(out), "\x00") {
		if p == "" {
			continue
		}
		st, err := os.Stat(filepath.Join(f.root, p))
		if err != nil || st.IsDir() {
			continue
		}
		listing.Files = append(listing.Files, secsurface.TreeFile{Path: p, Size: st.Size()})
	}
	return listing, nil
}
func (f trackedFSTree) ReadFile(_ context.Context, tf secsurface.TreeFile) ([]byte, error) {
	return os.ReadFile(filepath.Join(f.root, tf.Path))
}

func TestLeakGuardRepoHeadClean(t *testing.T) {
	tree := trackedFSTree{root: "../../.."}
	listing, err := tree.ListFiles(context.Background(), "HEAD")
	if err != nil {
		t.Fatalf("list tracked files: %v", err)
	}
	det := &leakGuardDetector{tree: tree, files: listing.Files}
	for _, cat := range []string{"secrets", "tailscale", "local_paths"} {
		res := det.Detect(context.Background(), secsurface.Target{}, secsurface.Check{
			ID:       "repo-" + cat,
			Detector: secsurface.Detector{Kind: secsurface.DetectorLeakGuard, Params: map[string]string{"category": cat}},
		})
		if res.Err != nil {
			t.Fatalf("%s: unexpected err: %v", cat, res.Err)
		}
		if res.Outcomes[0].Verdict != secsurface.VerdictPass {
			t.Errorf("%s on HEAD: want pass, got %+v", cat, res.Outcomes[0])
		}
	}
}
