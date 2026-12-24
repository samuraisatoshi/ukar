package secsurface

import (
	"errors"
	"testing"
)

func edgeWrapper() EdgeWrapper {
	return EdgeWrapper{FQN: "m/infra/httpapi.RequireToken", AppliedIn: "m/app.NewServer", Reason: "token on each route",
		Covers: []string{"m/infra/httpapi"}, ExcludePackages: []string{"m/infra/httpapi/open"},
		ExcludeHandlers: []string{"m/infra/httpapi/icg.H.handleGraphUI"}}
}

func TestEdgeAuthValidate(t *testing.T) {
	if err := (EdgeAuth{Version: 1, Wrappers: []EdgeWrapper{edgeWrapper()}}).Validate(); err != nil {
		t.Fatalf("valid file: %v", err)
	}
	noCovers, noReason, emptyEx := edgeWrapper(), edgeWrapper(), edgeWrapper()
	noCovers.Covers = nil
	noReason.Reason = ""
	emptyEx.ExcludeHandlers = []string{" "}
	for name, e := range map[string]EdgeAuth{
		"version":     {Version: 2, Wrappers: []EdgeWrapper{edgeWrapper()}},
		"no wrapper":  {Version: 1},
		"no covers":   {Version: 1, Wrappers: []EdgeWrapper{noCovers}},
		"no reason":   {Version: 1, Wrappers: []EdgeWrapper{noReason}},
		"empty entry": {Version: 1, Wrappers: []EdgeWrapper{emptyEx}},
	} {
		if err := e.Validate(); !errors.Is(err, ErrGateFile) {
			t.Errorf("%s: want ErrGateFile, got %v", name, err)
		}
	}
}

func TestEdgeWrapperCovers(t *testing.T) {
	w := edgeWrapper()
	cases := map[string]bool{
		"m/infra/httpapi/kanban.Handlers.move":                true,
		"m/infra/httpapiv2.H.x":                               false, // whole segment only
		"m/infra/httpapi/open.H.x":                            false, // excluded package
		"m/infra/httpapi/open/sub.H.x":                        false,
		"m/infra/httpapi/icg.H.handleGraphUI":                 false, // excluded handler
		"m/infra/httpapi/icg.H.handleOther":                   true,
		"m/infra/webui.UIHandlers.handleDashboard":            false, // not covered
	}
	for h, want := range cases {
		if got := w.Guards(h); got != want {
			t.Errorf("Guards(%s) = %v, want %v", h, got, want)
		}
	}
	if got := PackageOf("m/a.b/c.T.m"); got != "m/a.b/c" {
		t.Errorf("PackageOf: %s", got)
	}
}
