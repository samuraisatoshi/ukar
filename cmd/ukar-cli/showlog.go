package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
)

var stepLogRe = regexp.MustCompile(`^step-(\d+)\.log$`)

// runShowLog prints a runbook run's on-disk step logs by run-id — workspace-
// agnostic (the logs live under $HOME/.ukar/runbook-runs/<run-id>/, addressable
// without a resolved workspace). Secrets are masked before display. With step>=0
// only that step is printed. This is the allowed way to read raw step logs
// (file_read blocks paths outside the project; Bash cat is disallowed).
func runShowLog(sty *styler, runID string, step int) int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
		return 1
	}
	dir := filepath.Join(home, ".ukar", "runbook-runs", runID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+fmt.Sprintf("run %q não encontrado (%s)", runID, dir))
		return 1
	}

	type stepLog struct {
		idx  int
		path string
	}
	var logs []stepLog
	for _, e := range entries {
		m := stepLogRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		logs = append(logs, stepLog{idx: n, path: filepath.Join(dir, e.Name())})
	}
	if len(logs) == 0 {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+"nenhum step-N.log em "+dir)
		return 1
	}
	sort.Slice(logs, func(i, j int) bool { return logs[i].idx < logs[j].idx })

	printed := 0
	for _, l := range logs {
		if step >= 0 && l.idx != step {
			continue
		}
		data, rerr := os.ReadFile(l.path)
		if rerr != nil {
			fmt.Fprintln(os.Stderr, sty.Fail(fmt.Sprintf("step %d: %s", l.idx, rerr.Error())))
			continue
		}
		fmt.Println(sty.Title(fmt.Sprintf("── step %d ──", l.idx)))
		fmt.Println(maskSecrets(string(data)))
		printed++
	}
	if step >= 0 && printed == 0 {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+fmt.Sprintf("step %d não encontrado no run %q", step, runID))
		return 1
	}
	return 0
}

