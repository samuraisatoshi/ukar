package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// oracleSynthesisDTO mirrors the synthesis field rag.oracle-search returns
// (internal/infra/httpapi/rag/oracle.go) — a deterministic grouping of the
// same ranked results by chunk_type, not a separate query.
type oracleSynthesisDTO struct {
	OQueEParaQueServe []domrag.Result `json:"o_que_e_para_que_serve"`
	ComoUsar          []domrag.Result `json:"como_usar"`
	BoasPraticas      []domrag.Result `json:"boas_praticas"`
	Outros            []domrag.Result `json:"outros"`
}

// cmdHelp implements `ukar-cli help "texto"`: query rag.oracle-search and
// render its synthesis buckets instead of dumping raw JSON.
func cmdHelp(args []string) int {
	query := strings.Join(args, " ")
	ctx := context.Background()
	cli := newClient()
	sty := newStyler(detectTUI())

	var resp struct {
		Synthesis oracleSynthesisDTO `json:"synthesis"`
	}
	if err := cli.call(ctx, "rag.oracle-search", map[string]any{"query": query, "top_k": 8}, &resp); err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
		return 1
	}

	fmt.Println(sty.Title("Oracle: ") + query)
	printed := 0
	printed += printOracleBucket(sty, "O que é / para que serve", resp.Synthesis.OQueEParaQueServe)
	printed += printOracleBucket(sty, "Como usar", resp.Synthesis.ComoUsar)
	printed += printOracleBucket(sty, "Boas práticas", resp.Synthesis.BoasPraticas)
	printed += printOracleBucket(sty, "Outros", resp.Synthesis.Outros)
	if printed == 0 {
		fmt.Println(sty.Subtle("nenhum resultado"))
	}
	return 0
}

func printOracleBucket(sty *styler, heading string, results []domrag.Result) int {
	if len(results) == 0 {
		return 0
	}
	fmt.Println()
	fmt.Println(sty.Badge(heading))
	for _, r := range results {
		guide := r.Chunk.Metadata["source_guide"]
		fmt.Printf("  %s %s\n", sty.StepName(guide), sty.Subtle(fmt.Sprintf("(score %.2f)", r.Score)))
		fmt.Printf("  %s\n", strings.ReplaceAll(strings.TrimSpace(r.Chunk.Text), "\n", "\n  "))
	}
	return len(results)
}
