package tui

import (
	"fmt"
	"strings"
	"testing"
)

// lineJumpRow is the pane row where a jump to a line outside the settled
// zone lands.
func lineJumpRow(app *AppModel) int {
	return -jumpOffset(0, 1000, app.sourceRevealHeight(), jumpToLine)
}

func TestJumpOffset(t *testing.T) {
	t.Parallel()
	const height = 24 // margin 2, settled zone rows 2 to 8, line row 6
	for _, tt := range []struct {
		name     string
		row, top int
		kind     jumpKind
		want     int
	}{
		{"section below the pane", 100, 0, jumpToSection, 98},
		{"section on the last row", 23, 0, jumpToSection, 21},
		{"section just below the zone", 59, 50, jumpToSection, 57},
		{"section at the zone's end", 58, 50, jumpToSection, 50},
		{"section at the margin", 52, 50, jumpToSection, 50},
		{"section on the first row", 50, 50, jumpToSection, 48},
		{"section above the pane", 10, 50, jumpToSection, 8},
		{"section at the document start", 0, 0, jumpToSection, -2},
		{"line below the pane", 100, 0, jumpToLine, 94},
		{"line in the lower half", 70, 50, jumpToLine, 64},
		{"line in the zone", 55, 50, jumpToLine, 50},
		{"line above the pane", 10, 50, jumpToLine, 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := jumpOffset(tt.row, tt.top, height, tt.kind); got != tt.want {
				t.Fatalf("offset = %d, want %d", got, tt.want)
			}
		})
	}
	// A pane too short for a margin still shows the target.
	for height := 1; height < 8; height++ {
		for _, kind := range []jumpKind{jumpToLine, jumpToSection} {
			if at := 100 - jumpOffset(100, 0, height, kind); at < 0 || at >= height {
				t.Fatalf("height %d: target on row %d", height, at)
			}
		}
	}
}

func TestOutlineJumpLandsNearTop(t *testing.T) {
	var source strings.Builder
	for i := range 6 {
		fmt.Fprintf(&source, "## Section %d\n\n%s", i, strings.Repeat("text\n\n", 20))
	}
	app := setupPrivateAppWithDoc(t, source.String())
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app.rebuildContent()
	row := func(line int) int { return app.contentLayout.lineRanges[line].start - app.contentViewport.YOffset() }
	const first, second = 1, 43
	app.jumpOutlineLine(second)
	if got := row(second); got != 2 {
		t.Fatalf("heading below the pane landed on row %d, want 2", got)
	}
	if flash := app.sourceFlash; !flash.matches(app.tab()) || !flash.outline || flash.background() == (sourceJumpFlash{}).background() {
		t.Fatal("an outline jump must flash its heading in its own color")
	}
	// A heading one row above the last used to count as shown.
	app.contentViewport.SetYOffset(app.contentViewport.YOffset() - app.sourceRevealHeight() + 4)
	app.jumpOutlineLine(second)
	if got := row(second); got != 2 {
		t.Fatalf("heading low in the pane landed on row %d, want 2", got)
	}
	app.jumpOutlineLine(first)
	if got := app.contentViewport.YOffset(); got != 0 {
		t.Fatalf("first heading left the view at offset %d", got)
	}
}
