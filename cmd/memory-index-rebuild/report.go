package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	app "github.com/samuraisatoshi/ukar/internal/app/memoryindex"
	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
	infra "github.com/samuraisatoshi/ukar/internal/infra/memoryindex"
)

// listed shows at most 10 file names, then the count of the rest.
func listed(names []string) string {
	if len(names) <= 10 {
		return strings.Join(names, " ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:10], " "), len(names)-10)
}

func printReport(w io.Writer, rep app.Report, minTop3 float64) {
	p, c := rep.Proposed, rep.Current
	fmt.Fprintf(w, "ENTRIES %d\nLINES %d\nCHARS %d\nTOKENS %d (limit %d)\n", p.Entries, p.Lines, p.Chars, p.Tokens, ds.DefaultBudget().MaxTokens)
	fmt.Fprintf(w, "HOOK CHARS %d\nSHAPE %s\nRUNWAY %d (memories that can be added while the hooks stay at %d characters or more)\n",
		p.HookChars, p.Shape, p.Runway, ds.RunwayHookChars)
	for _, o := range p.Overruns {
		fmt.Fprintf(w, "OVER BUDGET: %s is %d, the limit is %d\n", o.What, o.Got, o.Max)
	}
	if c.Exists {
		fmt.Fprintf(w, "INDEX NOW %d chars, %d tokens, %d lines, version %s\n", c.Chars, c.Tokens, c.Lines, c.SHA256[:12])
	} else {
		fmt.Fprintln(w, "INDEX NOW none (the file does not exist)")
	}
	fmt.Fprintf(w, "COVERAGE missing %d, broken %d\n", len(rep.Coverage.Missing), len(rep.Coverage.Broken))
	if len(rep.Coverage.Missing) > 0 {
		fmt.Fprintln(w, "MISSING LINKS:", listed(rep.Coverage.Missing))
	}
	if len(rep.Coverage.Broken) > 0 {
		fmt.Fprintln(w, "BROKEN LINKS:", listed(rep.Coverage.Broken))
	}
	if r := rep.Retrieval; r != nil {
		fmt.Fprintf(w, "RETRIEVAL top-3 current %.0f%% proposed %.0f%% (checked %d, skipped %d, no line now %d, minimum %.0f%%)\n",
			100*r.Current, 100*r.Proposed, r.Checked, r.Skipped, r.CurrentMissing, 100*minTop3)
	}
}

func printReceipt(w io.Writer, rec ds.Receipt) {
	if rec.BackupPath == "" {
		fmt.Fprintln(w, "BACKUP none (there was no old index)")
	} else {
		fmt.Fprintf(w, "BACKUP %s\nBACKUP SHA256 %s\n", rec.BackupPath, rec.BackupSHA256)
	}
	fmt.Fprintf(w, "NEW SHA256 %s\nRESULT: index replaced (%d bytes)\n", rec.NewSHA256, rec.Bytes)
}

// printProposed prints the text of the proposed index when the user asked for it with -print.
func printProposed(ctx context.Context, w io.Writer, o options) error {
	if !o.show {
		return nil
	}
	reb, err := app.NewRebuilder(infra.DirSource{Dir: o.dir}, o.render, ds.DefaultBudget())
	if err != nil {
		return err
	}
	plan, err := reb.Plan(ctx)
	if err != nil {
		return err
	}
	fmt.Fprint(w, "--- proposed index ---\n", plan.Text)
	return nil
}
