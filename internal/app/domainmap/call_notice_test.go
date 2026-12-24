package dmapp_test

import (
	"context"
	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

func TestCallResolutionNotice_NamesOnlyLanguagesWithGaps(t *testing.T) {
	got := dmapp.CallResolutionNotice([]string{"kotlin", "Python", "csharp", "rust", "go", "cobol", "python", ""})
	for _, want := range []string{
		"python (receiver, free-or-static)",
		"csharp (receiver)",
		"rust (no call edges)",
		"go (call edges only after an analysis in type_check mode)",
		"does not prove that nothing calls",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("notice %q must contain %q", got, want)
		}
	}
	for _, not := range []string{"kotlin", "cobol"} {
		if strings.Contains(got, not) {
			t.Errorf("notice %q must not mention %q", got, not)
		}
	}
	if strings.Count(got, "python") != 1 {
		t.Errorf("a language given twice must be named once: %q", got)
	}
}

func TestCallResolutionNotice_NoneWhenEverythingResolvesOrIsUnknown(t *testing.T) {
	for _, langs := range [][]string{nil, {"kotlin"}, {"cobol"}, {"kotlin", "cobol", ""}} {
		if got := dmapp.CallResolutionNotice(langs); got != "" {
			t.Errorf("%v: want no notice, got %q", langs, got)
		}
	}
}

func TestDomainRootService_CallResolutionNotice_UsesTheLanguagesOfTheRegisteredRoots(t *testing.T) {
	repo := newFakeDomainRootRepo()
	svc := dmapp.NewDomainRootService(repo)
	ctx := context.Background()
	for _, r := range []struct{ name, path, lang string }{
		{"app", "/repo/app", "swift"}, {"lib", "/repo/lib", "kotlin"}, {"loose", "/repo/loose", ""},
	} {
		root, err := domainmap.NewDomainRoot("ws", r.name, r.path, r.lang)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Add(ctx, root); err != nil {
			t.Fatal(err)
		}
	}
	got := svc.CallResolutionNotice(ctx, "ws")
	if !strings.Contains(got, "swift (receiver, free-or-static)") || strings.Contains(got, "kotlin") {
		t.Errorf("notice %q must name swift and not kotlin", got)
	}
	if other := svc.CallResolutionNotice(ctx, "no-roots"); other != "" {
		t.Errorf("a workspace with no roots gets no notice, got %q", other)
	}
}
