package tlcrs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

func newTestRunner(t *testing.T, body string) *Runner {
	t.Helper()
	r := NewRunner(writeStub(t, MinVersion, body))
	r.Grace = 0
	return r
}

func writeSpec(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "spec.tla")
	if err := os.WriteFile(p, []byte("---- MODULE spec ----\n====\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func check(t *testing.T, r *Runner, timeout time.Duration) (formalspec.CheckResult, error) {
	t.Helper()
	return r.Check(context.Background(), formalspec.CheckRequest{SpecPath: writeSpec(t), Timeout: timeout})
}

const okBody = "echo 'Model checking completed. No error has been found.'\nexit 0"

func TestCheck_ValidRun(t *testing.T) {
	res, err := check(t, newTestRunner(t, okBody), 5*time.Second)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !res.Valid || res.Class != formalspec.ClassOK || res.ExitCode != 0 {
		t.Fatalf("result = %+v", res)
	}
	if res.Engine.Version != MinVersion || res.Engine.SHA256 == "" {
		t.Fatalf("engine = %+v", res.Engine)
	}
}

func TestCheck_ExitCodeGivesTheClassAndNoError(t *testing.T) {
	cases := map[string]formalspec.ResultClass{
		"2": formalspec.ClassRefused, "3": formalspec.ClassDefect, "4": formalspec.ClassLimit,
		"5": formalspec.ClassQualityWeak, "6": formalspec.ClassOntologyGap, "7": formalspec.ClassInductiveFail,
		"11": formalspec.ClassDeadlock, "12": formalspec.ClassInvariant, "13": formalspec.ClassTemporal,
		"150": formalspec.ClassSpecError, "151": formalspec.ClassCfgError, "200": formalspec.ClassOther,
	}
	for code, want := range cases {
		res, err := check(t, newTestRunner(t, "echo 'Error: bad'\nexit "+code), 5*time.Second)
		if err != nil {
			t.Fatalf("exit %s: a verdict is a result, not an error: %v", code, err)
		}
		if res.Class != want || res.Valid {
			t.Errorf("exit %s: class = %q valid = %v, want %q false", code, res.Class, res.Valid, want)
		}
	}
}

func TestCheck_ExitZeroWithoutTheSuccessLineIsNotValid(t *testing.T) {
	res, err := check(t, newTestRunner(t, "echo done\nexit 0"), 5*time.Second)
	if err != nil || res.Valid {
		t.Fatalf("valid = %v err = %v, want false nil", res.Valid, err)
	}
}

func TestCheck_SuccessLineInsideAnotherLineIsNotValid(t *testing.T) {
	body := "echo 'x Model checking completed. No error has been found. y'\nexit 0"
	res, _ := check(t, newTestRunner(t, body), 5*time.Second)
	if res.Valid {
		t.Fatal("a line that only contains the success text must not count")
	}
}

func TestCheck_SuccessLineWithNonZeroExitIsNotValid(t *testing.T) {
	res, _ := check(t, newTestRunner(t, "echo 'Model checking completed. No error has been found.'\nexit 12"), 5*time.Second)
	if res.Valid {
		t.Fatal("valid needs exit code 0")
	}
}

func TestCheck_SuccessLineBeyondTheTailCapStillCounts(t *testing.T) {
	body := "echo 'Model checking completed. No error has been found.'\nhead -c 200000 /dev/zero | tr '\\0' 'x'\necho\nexit 0"
	res, err := check(t, newTestRunner(t, body), 10*time.Second)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !res.Valid {
		t.Fatal("the success line was cut by the tail cap and valid fell to false")
	}
	if len(res.Output) > outputCap {
		t.Fatalf("output = %d bytes, want at most %d", len(res.Output), outputCap)
	}
}

func TestCheck_CallerTimeoutKillsTheEngine(t *testing.T) {
	start := time.Now()
	res, err := check(t, newTestRunner(t, "exec sleep 5"), 300*time.Millisecond)
	if err == nil || !res.TimedOut || res.Class != formalspec.ClassLimit {
		t.Fatalf("err = %v result = %+v, want a timeout", err, res)
	}
	if time.Since(start) > 4*time.Second {
		t.Fatal("the kill came too late")
	}
}

func TestCheck_EngineTimeLimitExitIsMarkedTimedOut(t *testing.T) {
	body := "echo 'Error: tlc-rs stopped: the time limit of 1 seconds was reached (1 seconds elapsed).'\nexit 4"
	res, err := check(t, newTestRunner(t, body), 5*time.Second)
	if err != nil || !res.TimedOut || res.Class != formalspec.ClassLimit {
		t.Fatalf("err = %v result = %+v", err, res)
	}
}

func TestCheck_SignalDeathIsAnError(t *testing.T) {
	_, err := check(t, newTestRunner(t, "kill -9 $$"), 5*time.Second)
	if err == nil || !strings.Contains(err.Error(), "signal") {
		t.Fatalf("err = %v, want a signal error", err)
	}
}

func TestCheck_ArgsFolderAndEnvironment(t *testing.T) {
	t.Setenv("UKAR_PG_DSN", "postgres://secret")
	body := "pwd\necho \"META=$2\"\necho \"ARGS=$*\"\necho \"DSN=${UKAR_PG_DSN:-unset}\"\nexit 0"
	spec := writeSpec(t)
	cfg := strings.TrimSuffix(spec, ".tla") + ".cfg"
	res, err := newTestRunner(t, body).Check(context.Background(), formalspec.CheckRequest{SpecPath: spec, ConfigPath: cfg, Timeout: 90 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	lines := strings.Split(res.Output, "\n")
	wantDir, _ := filepath.EvalSymlinks(filepath.Dir(spec))
	if gotDir, _ := filepath.EvalSymlinks(lines[0]); gotDir != wantDir {
		t.Errorf("working folder = %q, want %q", gotDir, wantDir)
	}
	if !strings.Contains(res.Output, "DSN=unset") {
		t.Error("the core env leaked to the engine")
	}
	args := lines[2]
	for _, want := range []string{"--tlcrs-max-time 90s", "--tlcrs-max-output 256MiB", "--tlcrs-max-memory 8GiB", "-config " + cfg} {
		if !strings.Contains(args, want) {
			t.Errorf("args %q must contain %q", args, want)
		}
	}
	if !strings.HasSuffix(args, " spec.tla") {
		t.Errorf("args %q must end with the spec file name", args)
	}
	meta := strings.TrimPrefix(lines[1], "META=")
	if _, statErr := os.Stat(meta); !os.IsNotExist(statErr) {
		t.Errorf("the metadir %q must be removed after the run", meta)
	}
}

func TestCheck_RelativeSpecPathIsRefused(t *testing.T) {
	_, err := newTestRunner(t, okBody).Check(context.Background(), formalspec.CheckRequest{SpecPath: "spec.tla", Timeout: time.Second})
	if err == nil {
		t.Fatal("a relative spec path must be refused")
	}
}

func TestCheck_MissingBinaryNamesTheInstallAndRunsNothing(t *testing.T) {
	r := &Runner{locate: func() (Binary, error) {
		return Locate("", func(string) (string, error) { return "", exec.ErrNotFound }, MinVersion)
	}}
	_, err := r.Check(context.Background(), formalspec.CheckRequest{SpecPath: writeSpec(t), Timeout: time.Second})
	if err == nil || !strings.Contains(err.Error(), "brew install") {
		t.Fatalf("err = %v, want the install text", err)
	}
	if _, engErr := r.Engine(); engErr == nil {
		t.Fatal("Engine must fail when the binary is missing")
	}
}

func TestTail_FindsTheSuccessLineAcrossWrites(t *testing.T) {
	tl := newTail(1024)
	for _, part := range []string{"Model checking comp", "leted. No error has", " been found.\n"} {
		if _, err := tl.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	if !tl.Success() {
		t.Fatal("the success line was split over writes and not found")
	}
}

func TestTail_KeepsOnlyTheLastBytes(t *testing.T) {
	tl := newTail(100)
	for i := 0; i < 50; i++ {
		_, _ = tl.Write([]byte(strings.Repeat("a", 30) + "\n"))
	}
	_, _ = tl.Write([]byte("END\n"))
	got := tl.String()
	if len(got) > 100 || !strings.HasSuffix(got, "END\n") {
		t.Fatalf("tail = %d bytes, %q", len(got), got)
	}
}

func TestBuildArgs_StrictAuditVacuityAndTrace(t *testing.T) {
	args := strings.Join(buildArgs(formalspec.CheckRequest{
		SpecPath:           "/tmp/ws/spec/Gate.tla",
		ConfigPath:         "/tmp/ws/spec/Gate.cfg",
		Timeout:            30 * time.Second,
		AuditStrict:        true,
		CheckVacuityStrict: true,
		TraceJSONPath:      "/tmp/ws/spec/trace.json",
	}, "/tmp/meta"), " ")
	for _, want := range []string{
		"--tlcrs-audit-strict",
		"--tlcrs-check-vacuity=strict",
		"--tlcrs-trace-json /tmp/ws/spec/trace.json",
		"-config /tmp/ws/spec/Gate.cfg",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args %q missing %q", args, want)
		}
	}
}
