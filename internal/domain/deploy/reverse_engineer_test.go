package deploy

import (
	"strings"
	"testing"
)

func hasGapContaining(gaps []string, sub string) bool {
	for _, g := range gaps {
		if sub != "" && strings.Contains(g, sub) {
			return true
		}
	}
	return false
}

func TestAuditService_NotFound(t *testing.T) {
	a := AuditService("api", []string{"FOO"}, LiveServiceConfig{Found: false})
	if !hasGapContaining(a.Gaps, "not found") {
		t.Errorf("expected not-found gap, got %v", a.Gaps)
	}
}

func TestAuditService_ConnectorMissing(t *testing.T) {
	a := AuditService("api", nil, LiveServiceConfig{Found: true, VPCConnector: "", VPCEgress: ""})
	if !hasGapContaining(a.Gaps, "vpc_connector missing") {
		t.Errorf("expected connector gap, got %v", a.Gaps)
	}
	if !hasGapContaining(a.Gaps, "vpc_egress") {
		t.Errorf("expected egress gap, got %v", a.Gaps)
	}
}

func TestAuditService_HealthyNoGaps(t *testing.T) {
	a := AuditService("api", []string{"FOO", "BAR"}, LiveServiceConfig{
		Found: true, VPCConnector: "acme-api-connector", VPCEgress: "private-ranges-only",
		EnvKeys: []string{"FOO", "BAR"},
	})
	if len(a.Gaps) != 0 {
		t.Errorf("expected no gaps, got %v", a.Gaps)
	}
}

func TestAuditService_EnvKeyDrift(t *testing.T) {
	a := AuditService("api", []string{"FOO", "ONLY_MANIFEST"}, LiveServiceConfig{
		Found: true, VPCConnector: "c", VPCEgress: "e",
		EnvKeys: []string{"FOO", "ONLY_LIVE"},
	})
	if !hasGapContaining(a.Gaps, "ONLY_MANIFEST") {
		t.Errorf("expected manifest-only drift, got %v", a.Gaps)
	}
	if !hasGapContaining(a.Gaps, "ONLY_LIVE") {
		t.Errorf("expected live-only drift, got %v", a.Gaps)
	}
}
