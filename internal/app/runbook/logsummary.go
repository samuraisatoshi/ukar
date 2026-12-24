package runbookapp

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// LogCompleter is the minimal LLM interface the summarizer needs — Ollama gpt-oss
// in production, a fake in tests.
type LogCompleter interface {
	Complete(ctx context.Context, prompt string) (string, error)
}

// SummarizeOpts bounds the pipeline so summarization stays viable and never hangs
// or overflows the model context, regardless of log size.
type SummarizeOpts struct {
	MaxBytes   int // hard cap on bytes read from the log file
	ChunkChars int // per-chunk budget (~chars; tokens ≈ chars/4)
	MaxChunks  int // cap on map chunks
	HeadLines  int // lines kept verbatim from the top
	TailLines  int // lines kept verbatim from the bottom (outcome)
}

// DefaultSummarizeOpts returns conservative defaults; override via env at wiring.
func DefaultSummarizeOpts() SummarizeOpts {
	return SummarizeOpts{MaxBytes: 2 << 20, ChunkChars: 8000, MaxChunks: 12, HeadLines: 40, TailLines: 80}
}

var (
	ansiRe   = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
	signalRe = regexp.MustCompile(`(?i)error|fail|panic|exception|fatal|denied|traceback|non-zero|\bwarn`)
)

func isSignalLine(s string) bool { return signalRe.MatchString(s) }

// preFilterLog strips terminal noise, collapses consecutive duplicate lines, and —
// when the log is large — keeps head + all signal (error/warning) lines + tail, so
// the outcome and errors are never diluted.
func preFilterLog(raw string, opts SummarizeOpts) string {
	raw = ansiRe.ReplaceAllString(raw, "")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")

	var dedup []string
	last := "\x00"
	rep := 0
	flush := func() {
		if strings.TrimSpace(last) == "" {
			return // don't emit blank runs (or their count markers)
		}
		switch {
		case rep > 1:
			dedup = append(dedup, fmt.Sprintf("%s  (× %d)", last, rep))
		case rep == 1:
			dedup = append(dedup, last)
		}
	}
	for _, ln := range lines {
		t := strings.TrimRight(ln, " \t")
		if t == last {
			rep++
			continue
		}
		flush()
		last, rep = t, 1
	}
	flush()

	joined := strings.Join(dedup, "\n")
	if len(joined) <= opts.ChunkChars*2 {
		return joined
	}

	head := dedup
	if len(head) > opts.HeadLines {
		head = head[:opts.HeadLines]
	}
	tail := dedup
	if len(tail) > opts.TailLines {
		tail = tail[len(tail)-opts.TailLines:]
	}
	var signal []string
	for _, ln := range dedup {
		if isSignalLine(ln) {
			signal = append(signal, ln)
		}
	}
	if len(signal) > 200 {
		signal = signal[:200]
	}
	var b strings.Builder
	b.WriteString("=== início ===\n" + strings.Join(head, "\n"))
	if len(signal) > 0 {
		b.WriteString("\n=== linhas de erro/aviso ===\n" + strings.Join(signal, "\n"))
	}
	b.WriteString("\n=== fim ===\n" + strings.Join(tail, "\n"))
	return b.String()
}

// chunkText splits s into ~maxChars windows on line boundaries.
func chunkText(s string, maxChars int) []string {
	if maxChars <= 0 || len(s) <= maxChars {
		return []string{s}
	}
	var chunks []string
	var cur strings.Builder
	for _, ln := range strings.Split(s, "\n") {
		if cur.Len()+len(ln)+1 > maxChars && cur.Len() > 0 {
			chunks = append(chunks, cur.String())
			cur.Reset()
		}
		cur.WriteString(ln)
		cur.WriteByte('\n')
	}
	if cur.Len() > 0 {
		chunks = append(chunks, cur.String())
	}
	return chunks
}

// SummarizeLog reads the log at absPath (bounded to head+tail for huge files),
// pre-filters and masks it, then produces a concise PT-BR summary via map-reduce,
// always ending with the absolute log path. Errors must NOT fail the run.
func SummarizeLog(ctx context.Context, comp LogCompleter, absPath, stepDesc string, opts SummarizeOpts) (string, error) {
	data, truncated, err := readBounded(absPath, opts.MaxBytes)
	if err != nil {
		return "", err
	}
	text := runbook.MaskSecrets(preFilterLog(string(data), opts))
	// Silent successful commands (go build/vet) produce no output — don't ask the
	// LLM to summarize nothing; short-circuit with a canned note.
	if strings.TrimSpace(text) == "" {
		return "(sem saída capturada)\nlog completo: " + absPath, nil
	}
	chunks := chunkText(text, opts.ChunkChars)
	if len(chunks) > opts.MaxChunks {
		chunks = chunks[:opts.MaxChunks]
		truncated = true
	}

	var out string
	if len(chunks) <= 1 {
		out, err = comp.Complete(ctx, mapPrompt(stepDesc, text))
	} else {
		maps := make([]string, 0, len(chunks))
		for i, c := range chunks {
			s, e := comp.Complete(ctx, mapPrompt(fmt.Sprintf("%s (parte %d/%d)", stepDesc, i+1, len(chunks)), c))
			if e != nil {
				return "", e
			}
			maps = append(maps, s)
		}
		reduced := strings.Join(maps, "\n")
		for len(reduced) > opts.ChunkChars {
			var next []string
			for _, c := range chunkText(reduced, opts.ChunkChars) {
				s, e := comp.Complete(ctx, reducePrompt(stepDesc, c))
				if e != nil {
					return "", e
				}
				next = append(next, s)
			}
			reduced = strings.Join(next, "\n")
		}
		out, err = comp.Complete(ctx, reducePrompt(stepDesc, reduced))
	}
	if err != nil {
		return "", err
	}
	summary := strings.TrimSpace(out)
	if truncated {
		summary += "\n(log truncado para sumarização — ver arquivo completo)"
	}
	return summary + "\nlog completo: " + absPath, nil
}

// readBounded returns the file content, capped to maxBytes. For files larger than
// the cap it returns head + tail (the outcome lives at the end), flagging truncation.
func readBounded(path string, maxBytes int) ([]byte, bool, error) {
	if maxBytes <= 0 {
		maxBytes = 2 << 20
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, false, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	if fi.Size() <= int64(maxBytes) {
		buf := make([]byte, fi.Size())
		_, err = f.Read(buf)
		if err != nil && fi.Size() > 0 {
			return nil, false, err
		}
		return buf, false, nil
	}
	half := maxBytes / 2
	head := make([]byte, half)
	_, _ = f.Read(head)
	tail := make([]byte, half)
	if _, err := f.Seek(fi.Size()-int64(half), 0); err == nil {
		_, _ = f.Read(tail)
	}
	joined := append(head, []byte("\n...[log truncado no meio]...\n")...)
	return append(joined, tail...), true, nil
}

func mapPrompt(desc, chunk string) string {
	return "Você é um assistente de DevOps. Resuma de forma concisa (PT-BR) o que este trecho de log do comando \"" +
		desc + "\" mostra: ações principais, mudanças de estado, e QUALQUER erro/aviso (cite a mensagem). Seja objetivo.\n\n--- LOG ---\n" + chunk
}

func reducePrompt(desc, summaries string) string {
	return "Consolide os resumos parciais abaixo do comando \"" + desc +
		"\" num único resumo conciso (PT-BR): desfecho (sucesso/falha), passos-chave e erros/avisos relevantes. Não invente.\n\n--- RESUMOS PARCIAIS ---\n" + summaries
}
