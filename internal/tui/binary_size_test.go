package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	gitpkg "github.com/crittylabs/critty/v2/internal/git"
	"github.com/crittylabs/critty/v2/internal/icons"
)

func TestBinaryChangeSummary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		sizes  gitpkg.BinarySizes
		want   string
	}{
		{"bytes added", "added", gitpkg.BinarySizes{After: 999}, "A +999B"},
		{"unchanged size", "modified", gitpkg.BinarySizes{Before: 1000, After: 1000}, "M +1.0KB -1.0KB"},
		{"kilobytes", "modified", gitpkg.BinarySizes{Before: 2000, After: 9800}, "M +9.8KB -2.0KB"},
		{"trailing zero", "untracked", gitpkg.BinarySizes{After: 1000}, "A +1.0KB"},
		{"whole kilobytes", "added", gitpkg.BinarySizes{After: 10000}, "A +10KB"},
		{"unit rollover", "added", gitpkg.BinarySizes{After: 999500}, "A +1.0MB"},
		{"megabytes removed", "deleted", gitpkg.BinarySizes{Before: 1200000}, "D -1.2MB"},
		{"gigabytes", "added", gitpkg.BinarySizes{After: 2000000000}, "A +2.0GB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tab := FileTab{status: tc.status, isBinary: true, binarySizes: &tc.sizes}
			for _, compact := range []bool{false, true} {
				counts := tab.changeCounts(compact, icons.Plain)
				if got := ansi.Strip(counts); got != tc.want {
					t.Fatalf("compact=%t: got %q, want %q", compact, got, tc.want)
				}
				for _, field := range strings.Fields(counts)[1:] {
					runes, cells := renderedCells(field)
					value := tabAddedCount
					if runes[0] == '-' {
						value = tabDeletedCount
					}
					if !sameColor(cells[1].Fg, value.GetForeground()) || !sameColor(cells[len(cells)-1].Fg, measurementAccentStyle.GetForeground()) {
						t.Errorf("byte count does not distinguish the number from the unit: %q", field)
					}
				}
			}
		})
	}
}
