package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestScrollbarClickAndDragOnSharedBorder(t *testing.T) {
	app := setupPrivateAppWithDoc(t, strings.Repeat("line\n", 80))
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 120, Height: 30})
	_, top, x, bottom := app.contentBounds()
	width, focus := app.commentPanelWidth(), app.focused
	last := app.contentViewport.TotalLineCount() - (bottom - top)
	check := func(want int) {
		t.Helper()
		if got := app.contentViewport.YOffset(); got != want || app.commentPanelWidth() != width || app.focused != focus {
			t.Fatalf("offset %d, sidebar %d, focus %v; want %d, %d, %v", got, app.commentPanelWidth(), app.focused, want, width, focus)
		}
	}
	span := bottom - top - 1
	for _, row := range []int{span / 2, span, 0} {
		app = clickMouse(app, x, top+row)
		check((last*row + span/2) / span)
	}
	app = pressMouse(app, x, top+2)
	app = moveMouse(app, x+1, top+5)
	if strings.Contains(ansi.Strip(app.View().Content), "┆") {
		t.Fatal("scrolling showed a resize border")
	}
	if app.contentViewport.YOffset() == 0 {
		t.Fatal("vertical drag did not scroll before release")
	}
	app = moveMouse(app, x-20, bottom+3)
	check(last)
	app = releaseMouse(app, x-20, top+2)
	check(0)
	app = moveMouse(app, x, bottom)
	check(0)

	app = pressMouse(app, x, top+span/2)
	app, _ = updateApp(app, tea.BlurMsg{})
	app = releaseMouse(app, x, bottom-1)
	check(0)

	app = pressMouse(app, x, top+span/2)
	app = dragPaneTo(t, app, x-6, top+span/2+1)
	app = releaseMouse(app, x-8, bottom)
	width += 8
	check(0)
}

func TestHelpScrollbar(t *testing.T) {
	app := setupPrivateAppWithDoc(t, strings.Repeat("line\n", 100))
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 90, Height: 24})
	app = pressAltKey(app, '?')
	start, _ := helpScrollControls(app)
	page, last := app.helpScrollBounds()
	_, layout := app.renderReviewScreen()
	for _, r := range layout.modalRegions {
		if r.action.dialog {
			x := r.rect.right - 1
			app = clickMouse(app, x, start+page-1)
			if app.modal != helpModal || app.helpOffset != last || app.contentViewport.YOffset() != 0 {
				t.Fatalf("Help offset %d, want %d with document unchanged", app.helpOffset, last)
			}
			app = pressMouse(app, x, start+page-1)
			app = releaseMouse(app, x, start)
			if app.helpOffset != 0 {
				t.Fatal("drag did not return to top")
			}
			return
		}
	}
	t.Fatal("missing Help frame")
}

func TestEditorScrollbar(t *testing.T) {
	app := setupPrivateAppWithDoc(t, "text\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.modal = fileCommentModal
	app.modalTextarea.Focus()
	text := strings.Repeat("line\n", 50)
	app.modalTextarea.SetValue(text)
	_, layout := app.renderReviewScreen()
	for _, r := range layout.modalRegions {
		if bar := r.action.scrollbar; bar != nil {
			app = clickMouse(app, r.rect.right-1, bar.track)
			if got := app.modalTextarea.ScrollYOffset(); got != 0 {
				t.Fatalf("editor offset = %d, want 0", got)
			}
			app = clickMouse(app, r.rect.right-1, bar.track+bar.page-1)
			if got := app.modalTextarea.ScrollYOffset(); got != bar.limit || app.modalTextarea.Value() != text {
				t.Fatalf("editor offset = %d, want %d with draft unchanged", got, bar.limit)
			}
			return
		}
	}
	t.Fatal("missing editor scrollbar")
}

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
			app := setupPrivateAppWithDoc(t, "text\n")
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
				_, top, right, _ := app.commentBounds()
				app = clickMouse(app, right, top+starts[i]+view.Height()-1)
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

func TestScrollablePickerRangeInBottomBorder(t *testing.T) {
	filePicker := func(t *testing.T) AppModel {
		app := newFileSelectApp()
		for i := range 30 {
			app.tabs = append(app.tabs, FileTab{path: fmt.Sprintf("file%d.md", i), cursorLine: 1, state: &fileReview{}})
		}
		return pressAltKey(app, 'p')
	}
	formPicker := func(t *testing.T) AppModel {
		var source strings.Builder
		for i := range 30 {
			fmt.Fprintf(&source, "- [ ] Item %d <!-- form: id=item%d -->\n", i, i)
		}
		app, _ := formTestAppWithContent(t, source.String())
		return pressKey(app, 'F')
	}
	for _, tc := range []struct {
		name string
		app  func(*testing.T) AppModel
	}{
		{"files", filePicker}, {"forms", formPicker},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := tc.app(t)
			rendered, layout := app.renderReviewScreen()
			for _, region := range layout.modalRegions {
				if thumb := region.action.scrollbar; thumb != nil && thumb.limit > 0 {
					view := ansi.Strip(rendered)
					label := thumb.rangeLabel()
					if !strings.Contains(view, " "+label+" ─╯") || strings.Count(view, label) != 1 {
						t.Fatalf("range %q is not exclusively in the bottom border:\n%s", label, view)
					}
					return
				}
			}
			t.Fatal("missing picker scrollbar")
		})
	}
}
