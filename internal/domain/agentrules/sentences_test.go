package agentrules

import (
	"reflect"
	"testing"
)

func TestSentencesTable(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"empty text", "", nil},
		{"five words are dropped", "One two three four five.", nil},
		{"six words are kept", "One two three four five six.", []string{"one two three four five six"}},
		{"case and spaces", "  WRITE   all agent TEXT in  English  ", []string{"write all agent text in english"}},
		{"two sentences on one line", "Write all agent text in English. Reply in English even when asked.", []string{"write all agent text in english", "reply in english even when asked"}},
		{"a dot inside a name is not an end", "Edit the file.md before you commit the change.", []string{"edit the file.md before you commit the change"}},
		{"bullet marker", "- Never modify code without a card in doing.", []string{"never modify code without a card in doing"}},
		{"star marker and bold", "* **Never** modify code without a card in doing.", []string{"never modify code without a card in doing"}},
		{"heading marker", "## Always inspect existing code before you change it", []string{"always inspect existing code before you change it"}},
		{"numbered marker", "1. Query the next step before any card lifecycle action.", []string{"query the next step before any card lifecycle action"}},
		{"quote marker", "> Preserve unrelated worktree changes at all times please.", []string{"preserve unrelated worktree changes at all times please"}},
		{"backticks are removed", "Use `domainmap_where-is` for a known FQN today.", []string{"use domainmap_where-is for a known fqn today"}},
		{"table pipes", "| Never use file_read on a whole source file |", []string{"never use file_read on a whole source file"}},
		{"fenced code is skipped", "```\nNever use file_read on a whole source file.\n```\nAlways search before you read any file.", []string{"always search before you read any file"}},
		{"each line starts a sentence", "Always search before you read any file\nNever use file_read on a whole source file", []string{"always search before you read any file", "never use file_read on a whole source file"}},
		{"quotes and colons are trimmed", "\"Always search before you read any file:\"", []string{"always search before you read any file"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Sentences(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("Sentences(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestSentencesMinimumIsSix(t *testing.T) {
	if MinSentenceWords != 6 {
		t.Fatalf("MinSentenceWords = %d, want 6", MinSentenceWords)
	}
}
