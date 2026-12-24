package secsurfaceapp

// firebase_rules_text.go — the text matchers of the firebase_rules detector (CD-SECSURF-FIREBASE-PR-GATE).
// Comments are removed first; the newlines stay, so a hit keeps its line number.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	// allowIfTrue: allow with no condition, or with if true.
	allowIfTrue = regexp.MustCompile(`\ballow\s+[a-z]+(?:\s*,\s*[a-z]+)*\s*(?::\s*if\s+\(?\s*true\s*\)?\s*)?;`)
	// testMode: the test-mode rule that opens access until a date.
	testMode = regexp.MustCompile(`request\.time\s*<=?\s*timestamp\.date\s*\(`)
)

// stripComments replaces // and /* */ comments with spaces and keeps each newline. Text in quotes stays.
func stripComments(b []byte) []byte {
	out := make([]byte, 0, len(b))
	var quote byte
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case quote != 0:
			out = append(out, c)
			if c == '\\' && i+1 < len(b) {
				i++
				out = append(out, b[i])
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
			out = append(out, c)
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			for i < len(b) && b[i] != '\n' {
				out = append(out, ' ')
				i++
			}
			if i < len(b) {
				out = append(out, '\n')
			}
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			end := bytes.Index(b[i+2:], []byte("*/"))
			stop := len(b)
			if end >= 0 {
				stop = i + 2 + end + 2
			}
			for ; i < stop; i++ {
				if b[i] == '\n' {
					out = append(out, '\n')
				} else {
					out = append(out, ' ')
				}
			}
			i--
		default:
			out = append(out, c)
		}
	}
	return out
}

// ruleLineHits gives path:line for each match of re in the text with no comments.
func ruleLineHits(path string, b []byte, re *regexp.Regexp) []string {
	text := stripComments(b)
	var hits []string
	for _, loc := range re.FindAllIndex(text, -1) {
		hits = append(hits, path+":"+strconv.Itoa(bytes.Count(text[:loc[0]], []byte("\n"))+1))
	}
	return hits
}

// rtdbOpenRoot reads an RTDB rules file. The root .read or .write is open when it is true or the string "true".
func rtdbOpenRoot(path string, b []byte) ([]string, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(stripComments(b), &doc); err != nil {
		return nil, fmt.Errorf("%s is not a JSON object: %w", path, err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(doc["rules"], &root); err != nil || root == nil {
		return nil, fmt.Errorf("%s has no rules object", path)
	}
	var hits []string
	for _, key := range []string{".read", ".write"} {
		raw, ok := root[key]
		if !ok {
			continue
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("%s: root %s: %w", path, key, err)
		}
		switch x := v.(type) {
		case bool:
			if x {
				hits = append(hits, path+": root "+key+" is true")
			}
		case string:
			if strings.TrimSpace(x) == "true" {
				hits = append(hits, path+": root "+key+" is true")
			}
		default:
			return nil, fmt.Errorf("%s: root %s is not a bool or a string", path, key)
		}
	}
	return hits, nil
}
