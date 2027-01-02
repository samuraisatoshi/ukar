package filemanager

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// DefaultShuntMinLines is the line threshold above which unbounded reads are blocked.
const DefaultShuntMinLines = 350

const shuntBufBytes = 64 * 1024

// ShuntConfig controls server-side large-file read enforcement on file.read.
type ShuntConfig struct {
	Mode     string // "block" (default), "warn", or "off"
	MinLines int
}

// ShuntDecision is the result of evaluating a file.read request against the shunt guardrail.
type ShuntDecision struct {
	Blocked  bool
	Lines    int
	MinLines int
	Message  string
}

// ShuntConfigFromEnv reads UKAR_SHUNT_MODE, UKAR_SHUNT_MIN_LINES, and UKAR_RECOVERY_MODE.
func ShuntConfigFromEnv() ShuntConfig {
	minLines := DefaultShuntMinLines
	if raw := strings.TrimSpace(os.Getenv("UKAR_SHUNT_MIN_LINES")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			minLines = n
		}
	}
	if strings.TrimSpace(os.Getenv("UKAR_RECOVERY_MODE")) == "1" {
		return ShuntConfig{Mode: "off", MinLines: minLines}
	}
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("UKAR_SHUNT_MODE")))
	switch mode {
	case "warn", "off", "block":
		return ShuntConfig{Mode: mode, MinLines: minLines}
	default:
		return ShuntConfig{Mode: "block", MinLines: minLines}
	}
}

// CheckLargeUnboundedRead checks whether absPath exceeds cfg.MinLines with no offset or limit.
// Missing, directory, or unreadable paths return Blocked=false so ReadFile reports the normal error.
func CheckLargeUnboundedRead(absPath string, offset, limit int, cfg ShuntConfig) (ShuntDecision, error) {
	if offset >= 1 || limit >= 1 || cfg.Mode != "block" {
		return ShuntDecision{MinLines: cfg.MinLines}, nil
	}
	minLines := cfg.MinLines
	if minLines <= 0 {
		minLines = DefaultShuntMinLines
	}
	lines, ok, err := countRegularFileLines(absPath)
	if err != nil || !ok || lines <= minLines {
		return ShuntDecision{Lines: lines, MinLines: minLines}, nil
	}
	return ShuntDecision{
		Blocked:  true,
		Lines:    lines,
		MinLines: minLines,
		Message: fmt.Sprintf(
			"Blocked unbounded read: file has %d lines (limit: %d). Use doc_summarize (type overview, sections, or fit with need), file_read-section, domainmap_rag-search, or file_read with offset and limit. Set UKAR_SHUNT_MODE=warn or off to override.",
			lines, minLines,
		),
	}, nil
}

func countRegularFileLines(absPath string) (int, bool, error) {
	info, err := os.Stat(absPath)
	if err != nil || !info.Mode().IsRegular() {
		return 0, false, nil
	}
	if info.Size() == 0 {
		return 0, true, nil
	}
	f, err := os.Open(absPath)
	if err != nil {
		return 0, false, nil
	}
	defer f.Close()

	buf := make([]byte, shuntBufBytes)
	newlines := 0
	var lastByte byte
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			newlines += bytes.Count(buf[:n], []byte{'\n'})
			lastByte = buf[n-1]
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return 0, false, rerr
		}
	}
	if lastByte == '\n' {
		return newlines, true, nil
	}
	return newlines + 1, true, nil
}
