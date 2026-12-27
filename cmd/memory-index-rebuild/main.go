// Command memory-index-rebuild audits the MEMORY.md index of a memory folder and rebuilds it from the topic files.
// Without -apply it only plans and reports. With -apply it checks the budget and the retrieval, backs up the old
// index to a dated folder, and replaces it. Exit 0: ok. Exit 1: a limit or the retrieval check refused. Exit 2: an error.
// The MCP tools memory.audit and memory.index-rebuild run the same service.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	app "github.com/samuraisatoshi/ukar/internal/app/memoryindex"
	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
	infra "github.com/samuraisatoshi/ukar/internal/infra/memoryindex"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

type options struct {
	dir, archive, ollama, model, shape string
	apply, verify, show                bool
	minTop3, maxDrop                   float64
	render                             ds.Options // the rendering options, with the shape that -shape chose
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("memory-index-rebuild", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o options
	fs.StringVar(&o.dir, "memory-dir", "", "folder with the topic files and MEMORY.md")
	fs.StringVar(&o.archive, "archive-dir", "", "folder for the dated backup of the old index (needed with -apply)")
	fs.BoolVar(&o.apply, "apply", false, "replace the index after the checks")
	fs.BoolVar(&o.verify, "verify", true, "run the retrieval check with the local embedding model (needed with -apply)")
	fs.BoolVar(&o.show, "print", false, "print the proposed index")
	fs.Float64Var(&o.minTop3, "min-top3", app.DefaultMinTop3, "minimum share of memories that the index lines find again")
	fs.Float64Var(&o.maxDrop, "max-drop", -1, "largest fall of the retrieval, as a share, that is accepted (off when negative)")
	fs.StringVar(&o.ollama, "ollama-url", "http://localhost:11434", "URL of the local Ollama server")
	fs.StringVar(&o.model, "model", os.Getenv("OLLAMA_EMBED_MODEL"), "embedding model (required; or set OLLAMA_EMBED_MODEL)")
	fs.StringVar(&o.shape, "shape", string(ds.ShapePlain), "shape of the lines of the index: plain (file name, hook) or link ([label](file), hook)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "memory-index-rebuild:", err)
		return 2
	}
	shape, err := ds.ParseShape(o.shape)
	if err != nil {
		return fail(err)
	}
	o.render = ds.DefaultOptions()
	o.render.Shape = shape
	switch {
	case o.dir == "":
		return fail(errors.New("-memory-dir is required"))
	case o.apply && o.archive == "":
		return fail(errors.New("-apply needs -archive-dir, for the backup of the old index"))
	case o.apply && !o.verify:
		return fail(errors.New("-apply needs the retrieval check: do not set -verify=false"))
	}
	svc, err := app.NewService(infra.FixedFolder{Dir: o.dir, ArchiveDir: o.archive},
		infra.OllamaEmbedder{URL: o.ollama, Model: o.model}, o.render, ds.DefaultBudget())
	if err != nil {
		return fail(err)
	}
	ctx := context.Background()
	if !o.verify {
		return audit(ctx, svc, o, stdout, fail)
	}
	return rebuild(ctx, svc, o, stdout, fail)
}

// audit runs without the model: it reports the folder and refuses only when the proposed index breaks a limit.
func audit(ctx context.Context, svc *app.Service, o options, stdout io.Writer, fail func(error) int) int {
	rep, err := svc.Audit(ctx, "", false)
	if err != nil {
		return fail(err)
	}
	printReport(stdout, rep, o.minTop3)
	if err := printProposed(ctx, stdout, o); err != nil {
		return fail(err)
	}
	if len(rep.Proposed.Overruns) > 0 {
		fmt.Fprintln(stdout, "RESULT: refused (a limit failed)")
		return 1
	}
	fmt.Fprintln(stdout, "RESULT: ok, nothing written (use -apply to replace the index)")
	return 0
}

func rebuild(ctx context.Context, svc *app.Service, o options, stdout io.Writer, fail func(error) int) int {
	req := app.RebuildRequest{Confirm: o.apply, MinTop3: o.minTop3}
	if o.maxDrop >= 0 {
		req.MaxDrop = &o.maxDrop
	}
	res, err := svc.Rebuild(ctx, "", req)
	if err != nil && !errors.Is(err, ds.ErrRefused) {
		return fail(err)
	}
	printReport(stdout, res.Report, o.minTop3)
	if perr := printProposed(ctx, stdout, o); perr != nil {
		return fail(perr)
	}
	switch {
	case len(res.Gates) > 0:
		for _, g := range res.Gates {
			fmt.Fprintln(stdout, "GATE:", g)
		}
		fmt.Fprintln(stdout, "RESULT: refused (a limit or the retrieval check failed)")
		return 1
	case res.Unchanged:
		fmt.Fprintln(stdout, "RESULT: unchanged, the index is already what the topic files give; nothing written")
	case res.Applied:
		printReceipt(stdout, *res.Receipt)
	default:
		fmt.Fprintln(stdout, "RESULT: ok, nothing written (use -apply to replace the index)")
	}
	return 0
}
