package syshttp

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
)

func TestHealthcheck_ProbeTipiti(t *testing.T) {
	h := NewHealthcheckHandlers("").WithTipitiProber(func(_ context.Context) portability.ProbeResult {
		return portability.ProbeResult{Available: true, Version: "tipiti 1.8.0", MountTool: "/sbin/mount_nfs", NFSv3Ready: true}
	})
	st := h.probeTipiti(context.Background())
	if st.Status != "ok" || !strings.Contains(st.Detail, "nfsv3=/sbin/mount_nfs") {
		t.Fatalf("expected ok probe, got %+v", st)
	}

	hMissing := NewHealthcheckHandlers("").WithTipitiProber(func(_ context.Context) portability.ProbeResult {
		return portability.ProbeResult{Available: false, InstallHint: "install tipiti"}
	})
	stMissing := hMissing.probeTipiti(context.Background())
	if stMissing.Status != "warn" || !strings.Contains(stMissing.Detail, "install tipiti") {
		t.Fatalf("expected warn probe with hint, got %+v", stMissing)
	}

	hNoMount := NewHealthcheckHandlers("").WithTipitiProber(func(_ context.Context) portability.ProbeResult {
		return portability.ProbeResult{Available: true, Version: "tipiti 1.8.0", NFSv3Ready: false}
	})
	stNoMount := hNoMount.probeTipiti(context.Background())
	if stNoMount.Status != "warn" || !strings.Contains(stNoMount.Detail, "mount tool") {
		t.Fatalf("expected warn probe for missing mount tool, got %+v", stNoMount)
	}
}
