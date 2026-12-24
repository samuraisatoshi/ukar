package agentrules

import (
	"errors"
	"strings"
	"testing"
)

func TestNewLayerNeedsAName(t *testing.T) {
	if _, err := NewLayer("", "text"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
}

func TestLayerKeepsNameAndText(t *testing.T) {
	l, err := NewLayer("AGENTS.md", "some text")
	if err != nil || l.Name() != "AGENTS.md" || l.Text() != "some text" {
		t.Fatalf("layer = %q %q, error = %v", l.Name(), l.Text(), err)
	}
}

func TestLayerCharsCountCharactersAndNotBytes(t *testing.T) {
	l, _ := NewLayer("a", "≤≤≤≤")
	if l.Chars() != 4 {
		t.Fatalf("chars = %d, want 4 for four characters of 3 bytes", l.Chars())
	}
}

func TestLayerTokensAreCharsOverFourRoundedUp(t *testing.T) {
	cases := []struct {
		chars, want int
	}{{0, 0}, {1, 1}, {4, 1}, {5, 2}, {8, 2}, {9, 3}, {16148, 4037}}
	for _, c := range cases {
		l, _ := NewLayer("a", strings.Repeat("x", c.chars))
		if got := l.Tokens(); got != c.want {
			t.Errorf("%d chars: tokens = %d, want %d", c.chars, got, c.want)
		}
	}
}

func TestLayerIsOnDemandByDefaultAndAsEagerReturnsACopy(t *testing.T) {
	l, _ := NewLayer("a", "text")
	e := l.AsEager()
	if l.Eager() || !e.Eager() || e.Name() != "a" || e.Text() != "text" {
		t.Fatalf("original eager %v, copy eager %v: want false and true, with the same name and text", l.Eager(), e.Eager())
	}
}
