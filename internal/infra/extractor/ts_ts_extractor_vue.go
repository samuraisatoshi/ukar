//go:build cgo

// Package extractor — ts_ts_extractor_vue.go
// Vue single-file-component (.vue) support for TSTSFileExtractor (CD-DOMAINMAP-TS-VUE).
// Split out of ts_ts_extractor.go to keep that file under the 550-LOC guardrail.
package extractor

import (
	"context"
	"fmt"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	tstypescript "github.com/smacker/go-tree-sitter/typescript/typescript"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// extractVue parses each <script> block of a Vue SFC independently (a component may
// carry both <script> and <script setup>), accumulating entities/relations into one
// run and offsetting entity line numbers by each block's position in the file.
func (e *TSTSFileExtractor) extractVue(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	run := newTSRun(path, nil, workspaceID)
	for _, b := range extractVueScripts(source) {
		root, err := sitter.ParseCtx(context.Background(), b.content, tstypescript.GetLanguage())
		if err != nil {
			return domainmap.ExtractResult{}, fmt.Errorf("ts_ts: parse vue script %s: %w", path, err)
		}
		run.source = b.content
		run.lineOffset = b.lineOffset
		run.pass1(root)
		run.pass2(root)
	}
	return run.finalize(), nil
}

// vueBlock is one <script> block's content plus its zero-based line offset in the SFC.
type vueBlock struct {
	content    []byte
	lineOffset int
}

// extractVueScripts returns every <script>…</script> block of a Vue SFC in order,
// covering both plain <script> and <script setup lang="ts">. A minimal index scan (not
// a full HTML parser) is sufficient — SFC script blocks are not nested.
func extractVueScripts(source []byte) []vueBlock {
	s := string(source)
	lower := strings.ToLower(s)
	var blocks []vueBlock
	for pos := 0; ; {
		rel := strings.Index(lower[pos:], "<script")
		if rel < 0 {
			break
		}
		openIdx := pos + rel
		gtRel := strings.IndexByte(s[openIdx:], '>')
		if gtRel < 0 {
			break
		}
		contentStart := openIdx + gtRel + 1
		closeRel := strings.Index(lower[contentStart:], "</script>")
		if closeRel < 0 {
			break
		}
		contentEnd := contentStart + closeRel
		blocks = append(blocks, vueBlock{
			content:    []byte(s[contentStart:contentEnd]),
			lineOffset: strings.Count(s[:contentStart], "\n"),
		})
		pos = contentEnd + len("</script>")
	}
	return blocks
}
