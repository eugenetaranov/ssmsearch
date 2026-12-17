package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestHighlightPreservesText(t *testing.T) {
	name := "/app/Prod/db/prod-host"
	got := highlight(name, []string{"prod", "DB"}, plainSt)
	if plain := ansi.Strip(got); plain != name {
		t.Errorf("highlight changed text: %q", plain)
	}
}

func TestSanitize(t *testing.T) {
	got := sanitize("a\tb\r\nc\x1b[31md\x07")
	if want := "a b\nc[31md"; got != want {
		t.Errorf("sanitize() = %q, want %q", got, want)
	}
}

func TestExcerpt(t *testing.T) {
	long := strings.Repeat("a", 50) + " NEEDLE " + strings.Repeat("b", 50)
	tests := []struct {
		name  string
		value string
		terms []string
		w     int
		check func(string) bool
	}{
		{"short value kept", "hello", nil, 20, func(s string) bool { return s == "hello" }},
		{"newlines and tabs flattened", "a\n\tb\r\nc", nil, 20, func(s string) bool { return s == "a b c" }},
		{"control chars dropped", "a\x1b[31mb", nil, 20, func(s string) bool { return s == "a[31mb" }},
		{"no match keeps head", long, []string{"zzz"}, 20, func(s string) bool {
			return strings.HasPrefix(s, "aaa") && strings.HasSuffix(s, "…")
		}},
		{"window shows match", long, []string{"needle"}, 30, func(s string) bool {
			return strings.Contains(s, "NEEDLE") && strings.HasPrefix(s, "…") && strings.HasSuffix(s, "…")
		}},
		{"match at end", long + "END", []string{"end"}, 20, func(s string) bool {
			return strings.HasSuffix(s, "END") && strings.HasPrefix(s, "…")
		}},
		{"non-ascii", strings.Repeat("é", 40) + "needle", []string{"needle"}, 20, func(s string) bool {
			return strings.Contains(s, "needle")
		}},
		{"zero width", "hello", nil, 0, func(s string) bool { return s == "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := excerpt(tt.value, tt.terms, tt.w)
			if n := len([]rune(got)); n > tt.w {
				t.Errorf("excerpt is %d runes, want <= %d: %q", n, tt.w, got)
			}
			if !tt.check(got) {
				t.Errorf("unexpected excerpt %q", got)
			}
		})
	}
}
