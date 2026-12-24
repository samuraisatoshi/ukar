package secsurfaceapp

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

type markDetector string

func (m markDetector) Detect(context.Context, secsurface.Target, secsurface.Check) secsurface.DetectorResult {
	return secsurface.DetectorResult{Digest: string(m)}
}

func TestAttackPathDetectorPicksTheGraph(t *testing.T) {
	d := attackPathDetector{infra: markDetector("infra"), code: markDetector("code")}
	if got := d.Detect(context.Background(), secsurface.Target{}, infraCheck()).Digest; got != "infra" {
		t.Errorf("graph infra: %s", got)
	}
	if got := d.Detect(context.Background(), secsurface.Target{}, codeCheck()).Digest; got != "code" {
		t.Errorf("graph code: %s", got)
	}
	bad := codeCheck()
	bad.Detector.Params = map[string]string{"graph": "code", "max_depth": "99"}
	if res := d.Detect(context.Background(), secsurface.Target{}, bad); res.Err == nil || !strings.Contains(res.Err.Error(), "max_depth") {
		t.Errorf("a bad depth is an error: %+v", res)
	}
	if _, ok := NewDetectors(DetectorDeps{})[secsurface.DetectorAttackPath]; !ok {
		t.Error("attack_path must be registered")
	}
	// With no readers wired, the detector fails closed with a cause, never an empty pass.
	res := NewDetectors(DetectorDeps{})[secsurface.DetectorAttackPath].Detect(context.Background(), secsurface.Target{}, infraCheck())
	if res.Err == nil || !strings.Contains(res.Err.Error(), "required") {
		t.Errorf("no readers: %+v", res)
	}
}
