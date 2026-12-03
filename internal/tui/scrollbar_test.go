package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestSidebarScrollThumbsAreIndependent(t *testing.T) {
	for _, tc := range []struct {
		name string
		view sidebarView
	}{
		{"story", storyView},
		{"files and outline", filesView},
		{"comments", commentsView},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupAppWithDoc(t, "text\n")
			app.sidebarView = tc.view
			app.commentViewport.SetHeight(12)
			app.commentViewport.SetWidth(app.commentPanelWidth() - 4)
			app.story.viewport = app.commentViewport
			app.outline.rows = make([]outlineSymbol, 40)
			app.layoutFilesSidebar()

			views := []*viewport.Model{&app.commentViewport}
			starts := []int{0}
			switch tc.view {
			case storyView:
				views[0] = &app.story.viewport
			case filesView:
				views = []*viewport.Model{&app.fileTree.viewport, &app.outline.viewport}
				starts = append(starts, app.fileTree.viewport.Height()+1)
			}
			for _, view := range views {
				view.SetContent(strings.Repeat("text\n", 99) + "text")
			}
			rows := func() []int {
				var got []int
				x := app.commentPanelWidth() - 1
				for row, line := range strings.Split(app.renderSidebarPane(), "\n")[1:] {
					if ansi.Strip(ansi.Cut(line, x, x+1)) == scrollThumbGlyph {
						got = append(got, row)
					}
				}
				return got
			}
			for i, view := range views {
				if got := rows(); !slices.Equal(got, starts) {
					t.Fatalf("thumb rows = %v, want %v", got, starts)
				}
				view.GotoBottom()
				starts[i] += view.Height() - 1
			}
			if got := rows(); !slices.Equal(got, starts) {
				t.Fatalf("bottom thumb rows = %v, want %v", got, starts)
			}
			for _, view := range views {
				view.SetContent("fits")
			}
			if got := rows(); len(got) != 0 {
				t.Fatalf("thumbs remaining when content fits = %v", got)
			}
		})
	}
}

func TestScrollThumbPreservesFrameStyleAndContent(t *testing.T) {
	style := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Blue).Padding(1, 2).Width(12)
	frame := style.Render("a │\nwide 界")
	thumb := newScrollThumb(0, 5, 2, 3)
	got := paintScrollThumbs(frame, style, thumb)
	want := strings.Split(frame, "\n")
	row := style.GetBorderTopSize() + style.GetPaddingTop() + 1
	want[row] = strings.Replace(want[row], "│", scrollThumbGlyph, 2)
	// Restore the left border. The right border alone uses the half block.
	want[row] = strings.Replace(want[row], scrollThumbGlyph, "│", 1)
	if got != strings.Join(want, "\n") {
		t.Fatalf("frame after scrolling = %q, want %q", got, strings.Join(want, "\n"))
	}
	if got := paintScrollThumbs(frame, style, newScrollThumb(0, 2, 2, 0)); got != frame {
		t.Fatal("fitting content changed the frame")
	}
}
