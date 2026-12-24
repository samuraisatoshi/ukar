package ref

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type memReports map[string]string

func (m memReports) Get(_ context.Context, key string) ([]byte, bool, error) {
	b, ok := m[key]
	return []byte(b), ok, nil
}

func TestSecSurfReportResolver(t *testing.T) {
	key := "WS@abc#r#t#i#e"
	reg := NewRegistry()
	reg.Register(NewSecSurfReportResolver(memReports{key: `{"key":"` + key + `","summary":{"fail":1}}`}))
	ctx := context.Background()
	c, err := reg.Resolve(ctx, Scope{WorkspaceID: "WS", SessionID: "s"}, "ref:secsurf-report:"+key, 0, 100)
	if err != nil || !strings.Contains(c.Text, `"fail": 1`) || c.TotalLines < 3 {
		t.Fatalf("read: %+v %v", c, err)
	}
	if _, err := reg.Resolve(ctx, Scope{WorkspaceID: "OTHER", SessionID: "s"}, "ref:secsurf-report:"+key, 0, 100); !errors.Is(err, ErrUnknownRef) {
		t.Errorf("another workspace must not read the report: %v", err)
	}
	if _, err := reg.Resolve(ctx, Scope{WorkspaceID: "WS", SessionID: "s"}, "ref:secsurf-report:WS@absent", 0, 100); !errors.Is(err, ErrUnknownRef) {
		t.Errorf("absent: %v", err)
	}
	if _, err := reg.Resolve(ctx, Scope{WorkspaceID: "WS", SessionID: "s"}, "ref:secsurf-report:nokey", 0, 100); !errors.Is(err, ErrBadRef) {
		t.Errorf("bad id: %v", err)
	}
}
