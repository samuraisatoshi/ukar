package tlcrs

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

const goodSpec = "---- MODULE good ----\nEXTENDS Naturals\nVARIABLE x\nInit == x = 0\n====\n"

func TestParse_ValidSpecRunsTheSanyModeOnAFileNamedAfterTheModule(t *testing.T) {
	body := "echo \"ARGS=$*\"\necho \"FILE=$(ls)\"\necho \"DSN=${UKAR_PG_DSN:-unset}\"\nexit 0"
	t.Setenv("UKAR_PG_DSN", "postgres://secret")
	res, err := newTestRunner(t, body).Parse(context.Background(), goodSpec)
	if err != nil || !res.Valid || res.Class != formalspec.ClassOK {
		t.Fatalf("result = %+v err = %v", res, err)
	}
	if res.Engine.Version != MinVersion {
		t.Errorf("engine = %+v", res.Engine)
	}
}

func TestParse_StubSeesTheModuleFileAndACleanEnv(t *testing.T) {
	body := "echo \"ARGS=$*\"\necho \"FILE=$(ls)\"\necho \"DSN=${UKAR_PG_DSN:-unset}\"\nexit 3"
	t.Setenv("UKAR_PG_DSN", "postgres://secret")
	res, err := newTestRunner(t, body).Parse(context.Background(), goodSpec)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	joined := strings.Join(res.Errors, "|")
	for _, want := range []string{"ARGS=--tlcrs-sany good.tla", "FILE=good.tla", "DSN=unset"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostics %q must contain %q", joined, want)
		}
	}
}

func TestParse_SpecErrorKeepsTheMessageAndDropsTheNoise(t *testing.T) {
	body := "echo 'Parsing file /tmp/secret/path/good.tla'\necho 'Semantic processing of module good'\necho '***Parse Error***'\necho 'Encountered token at line 4'\nexit 150"
	res, err := newTestRunner(t, body).Parse(context.Background(), goodSpec)
	if err != nil || res.Valid || res.Class != formalspec.ClassSpecError || res.ExitCode != 150 {
		t.Fatalf("result = %+v err = %v", res, err)
	}
	if len(res.Errors) != 2 || res.Errors[0] != "***Parse Error***" {
		t.Fatalf("errors = %q, want the 2 message lines only", res.Errors)
	}
}

func TestParse_EngineFailureNamesItsClass(t *testing.T) {
	res, err := newTestRunner(t, "exit 2").Parse(context.Background(), goodSpec)
	if err != nil || res.Valid || res.Class != formalspec.ClassRefused {
		t.Fatalf("result = %+v err = %v", res, err)
	}
	if len(res.Errors) != 1 || !strings.Contains(res.Errors[0], "refused (exit 2)") {
		t.Fatalf("errors = %q", res.Errors)
	}
}

func TestParse_NoModuleHeaderIsASpecErrorAndRunsNothing(t *testing.T) {
	marker := t.TempDir() + "/ran"
	res, err := newTestRunner(t, "touch "+marker+"\nexit 0").Parse(context.Background(), "no header here\n")
	if err != nil || res.Valid || res.Class != formalspec.ClassSpecError || len(res.Errors) != 1 {
		t.Fatalf("result = %+v err = %v", res, err)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("the engine must not run for a spec with no module header")
	}
}

func TestParse_ModuleNameWithPathCharactersIsNotAHeader(t *testing.T) {
	spec := "---- MODULE ../evil ----\n====\n"
	res, err := newTestRunner(t, "exit 0").Parse(context.Background(), spec)
	if err != nil || res.Valid {
		t.Fatalf("a module name with path characters must not pass: %+v %v", res, err)
	}
}

func TestParse_TooBigSpecIsAnError(t *testing.T) {
	big := "---- MODULE big ----\n" + strings.Repeat("x", maxSpecBytes)
	_, err := newTestRunner(t, "exit 0").Parse(context.Background(), big)
	if err == nil {
		t.Fatal("a spec over the limit must be refused")
	}
}

func TestParse_MissingBinaryWrapsTheUnavailableError(t *testing.T) {
	r := &Runner{locate: func() (Binary, error) {
		return Locate("", func(string) (string, error) { return "", exec.ErrNotFound }, MinVersion)
	}}
	_, err := r.Parse(context.Background(), goodSpec)
	if !errors.Is(err, formalspec.ErrEngineUnavailable) || !strings.Contains(err.Error(), "brew install") {
		t.Fatalf("err = %v, want ErrEngineUnavailable with the install text", err)
	}
}

func TestParse_SignalDeathIsAnError(t *testing.T) {
	_, err := newTestRunner(t, "kill -9 $$").Parse(context.Background(), goodSpec)
	if err == nil || !strings.Contains(err.Error(), "signal") {
		t.Fatalf("err = %v, want a signal error", err)
	}
}

func TestDiagnostics_CapsTheLinesAndTheWidth(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 100; i++ {
		sb.WriteString(strings.Repeat("e", 1000) + "\n")
	}
	lines := diagnostics(sb.String())
	if len(lines) != maxDiagLines || len(lines[0]) != maxDiagWidth {
		t.Fatalf("lines = %d, width = %d", len(lines), len(lines[0]))
	}
}

func TestLocate_AllFailuresWrapTheUnavailableError(t *testing.T) {
	stub := writeStub(t, "0.2.1", "exit 0")
	for name, env := range map[string]string{"too old": stub, "relative": "bin/tlc-rs", "missing": "/nonexistent/tlc-rs"} {
		if _, err := Locate(env, failLookPath(t), MinVersion); !errors.Is(err, formalspec.ErrEngineUnavailable) {
			t.Errorf("%s: err = %v, want ErrEngineUnavailable", name, err)
		}
	}
}
