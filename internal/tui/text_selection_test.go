package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestDragTextAndCopy(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, content, want string
		start, end          int
		reverse             bool
		copyKey             rune
	}{
		{name: "inline code", content: "before `word` after", start: 8, end: 12, want: "`word`"},
		{name: "reverse vi copy", content: "before `word` after", start: 8, end: 12, want: "`word`", reverse: true, copyKey: 'Y'},
		{name: "partial link", content: "before [long label](https://example.org/a_(b)) after", start: 7, end: 11, want: "[long](https://example.org/a_(b))"},
		{name: "unicode", content: "`日本語 é 👩‍💻`", start: 1, end: 12, want: "`日本語 é 👩‍💻`"},
		{name: "inside wide character", content: "`日本語`", start: 2, end: 5, want: "`日本`"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, tt.content+"\n")
			app.width, app.height = 100, 24
			app.recalculateLayout()
			app.rebuildContent()
			left, top, _, _ := app.contentBounds()
			x, y := left+gutterWidth, top+app.contentLayout.textSpans[0].row
			start, end := x+tt.start, x+tt.end
			if tt.reverse {
				start, end = end, start
			}
			app = pressMouse(app, start, y)
			app = moveMouse(app, end, y)
			app = releaseMouse(app, end, y)
			if app.modal != noModal || app.tab().selecting || app.textSelection.dragging {
				t.Fatal("text drag entered line selection or opened a dialog")
			}
			if got := app.selectedText(); got != tt.want {
				t.Fatalf("selected = %q, want %q", got, tt.want)
			}
			before := ansi.Strip(app.contentViewport.GetContent())
			copyKey := tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt}
			if tt.copyKey != 0 {
				copyKey = tea.KeyPressMsg{Code: tt.copyKey}
			}
			app, cmd := updateApp(app, copyKey)
			if cmd == nil || !reflect.DeepEqual(cmd(), tea.SetClipboard(tt.want)()) {
				t.Fatal("copy did not emit the selected text through OSC 52")
			}
			if app.killRing.current() != tt.want || app.textSelection.active {
				t.Fatalf("kill ring = %q, selection = %+v", app.killRing.current(), app.textSelection)
			}
			if ansi.Strip(app.contentViewport.GetContent()) != before {
				t.Fatal("selection decoration changed the rendered text")
			}
		})
	}
}

func TestTextSelectionWrappedRowsAndBlankLines(t *testing.T) {
	content := "one two three four five six seven eight nine ten eleven twelve\n\nlast line"
	app := setupPrivateAppWithDoc(t, content)
	app.width, app.height = 70, 32
	app.recalculateLayout()
	app.rebuildContent()
	spans := app.contentLayout.textSpans
	if len(spans) < 4 {
		t.Fatal("fixture did not wrap")
	}
	left, top, _, _ := app.contentBounds()
	first, last := spans[0], spans[len(spans)-1]
	app = pressMouse(app, left+first.left, top+first.row)
	app = moveMouse(app, left+last.left+ansi.StringWidth(last.text), top+last.row)
	app = releaseMouse(app, left+last.left+ansi.StringWidth(last.text), top+last.row)
	if got := app.selectedText(); got != content {
		t.Fatalf("selected = %q, want %q", got, content)
	}
}

func TestDragTextReusesRenderedLayout(t *testing.T) {
	t.Parallel()
	app := setupPrivateAppWithDoc(t, "# Heading\n\n| Name | Details |\n| --- | --- |\n| Alpha | First<br>Second |\n| Beta | `code` |\n\n```text\nexample\n```\n")
	app.width, app.height = 100, 30
	app.recalculateLayout()
	app.rebuildContent()
	var first, last contentTextSpan
	for _, span := range app.contentLayout.textSpans {
		if strings.Contains(span.text, "First") {
			first = span
		}
		if strings.Contains(span.text, "Second") {
			last = span
		}
	}
	left, top, _, _ := app.contentBounds()
	app = pressMouse(app, left+first.left+2, top+first.row)
	app = moveMouse(app, left+last.left+3, top+last.row)
	spans := app.contentLayout.textSpans
	buttons := len(app.contentLayout.codeCopyButtons)
	if buttons == 0 || !app.hasTextSelection() {
		t.Fatal("missing initial selection or code copy button")
	}
	for _, x := range []int{4, 6, 5} {
		app = moveMouse(app, left+last.left+x, top+last.row)
		if &app.contentLayout.textSpans[0] != &spans[0] {
			t.Fatal("extending the drag rebuilt the source layout")
		}
		if len(app.contentLayout.codeCopyButtons) != buttons {
			t.Fatal("extending the drag duplicated code copy buttons")
		}
	}
	content, selected := app.contentViewport.GetContent(), app.selectedText()
	app.rebuildContent()
	if got := app.contentViewport.GetContent(); got != content {
		t.Fatal("cached drag rendering differs from a full rebuild")
	}
	if got := app.selectedText(); got != selected || got != "First<br>Sec" {
		t.Fatalf("selected text = %q, before rebuild = %q", got, selected)
	}
}

func TestTextSelectionCopyButtonCancelAndLayoutChange(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"button", "escape", "resize", "click", "scroll"} {
		t.Run(action, func(t *testing.T) {
			app := setupPrivateAppWithDoc(t, "`word` "+strings.Repeat("long text ", 10)+"\n")
			app.width, app.height = 100, 30
			app.recalculateLayout()
			app.rebuildContent()
			left, top, _, _ := app.contentBounds()
			app = pressMouse(app, left+gutterWidth+1, top)
			app = releaseMouse(app, left+gutterWidth+5, top)
			switch action {
			case "button":
				_, layout := app.renderReviewScreen()
				if !layout.has(buttonCopyText) {
					t.Fatal("missing copy button")
				}
				var cmd tea.Cmd
				app, cmd = clickMouseCmd(app, layout.rect(buttonCopyText).left, layout.rect(buttonCopyText).top)
				if cmd == nil || !reflect.DeepEqual(cmd(), tea.SetClipboard("`word`")()) {
					t.Fatal("copy button did not copy text")
				}
			case "escape":
				app = pressKey(app, tea.KeyEscape)
			case "resize":
				app, _ = updateApp(app, tea.WindowSizeMsg{Width: 70, Height: 30})
			case "click":
				app = clickMouse(app, left+gutterWidth+1, top)
			case "scroll":
				app.contentViewport.ScrollDown(1)
				app.rebuildContent()
				if app.selectedText() != "`word`" {
					t.Fatal("scrolling lost selection")
				}
				return
			}
			if app.selectedText() != "" {
				t.Fatal("stale text selection survived")
			}
		})
	}
}

func TestTextSelectionDiffSides(t *testing.T) {
	for _, split := range []bool{false, true} {
		for _, old := range []bool{false, true} {
			t.Run(fmt.Sprintf("split=%v/old=%v", split, old), func(t *testing.T) {
				app := patchApp(t, formatsPatch)
				app.split = split
				app.rebuildContent()
				want := "new one"
				if old {
					want = "old one"
				}
				var span contentTextSpan
				found := false
				for _, candidate := range app.contentLayout.textSpans {
					if candidate.text == want {
						span, found = candidate, true
						break
					}
				}
				if !found {
					t.Fatalf("missing %q", want)
				}
				app.contentViewport.SetYOffset(span.row)
				left, top, _, _ := app.contentBounds()
				y := top + span.row - app.contentViewport.YOffset()
				app = pressMouse(app, left+span.left, y)
				end := left + span.left + ansi.StringWidth(want)
				app = releaseMouse(app, end, y)
				if got := app.selectedText(); got != want {
					t.Fatalf("selected = %q, want %q", got, want)
				}
			})
		}
	}
}

func TestTextSelectionCopyButtonFitsShortTerminal(t *testing.T) {
	app := setupParallelAppWithDoc(t, "`word`\n")
	app.width, app.height = 54, 18
	app.recalculateLayout()
	app.rebuildContent()
	height := app.contentViewport.Height()
	left, top, _, _ := app.contentBounds()
	app = pressMouse(app, left+gutterWidth+1, top)
	app = releaseMouse(app, left+gutterWidth+5, top)
	_, layout := app.renderReviewScreen()
	if !layout.has(buttonCopyText) || layout.rect(buttonCopyText).bottom > app.height {
		t.Fatalf("copy button is outside the terminal: %+v", layout.rect(buttonCopyText))
	}
	app = pressKey(app, tea.KeyEscape)
	app, _ = updateApp(app, noticeExpiredMsg(app.notice.generation))
	if app.contentViewport.Height() != height {
		t.Fatal("cancel did not restore the content height")
	}
}

func TestTextSelectionTableSource(t *testing.T) {
	t.Parallel()
	for _, whole := range []bool{false, true} {
		t.Run(fmt.Sprintf("whole=%v", whole), func(t *testing.T) {
			content := "| small | other |\n| --- | --- |\n| x | much longer |"
			app := setupPrivateAppWithDoc(t, content)
			app.width, app.height = 100, 30
			app.recalculateLayout()
			app.rebuildContent()
			spans := app.contentLayout.textSpans
			first, last := spans[0], spans[0]
			start := strings.Index(first.text, "small")
			end := start + len("small")
			want := "small"
			if whole {
				last = spans[len(spans)-1]
				start, end, want = 0, len(last.text), content
			}
			left, top, _, _ := app.contentBounds()
			app = pressMouse(app, left+first.left+ansi.StringWidth(first.text[:start]), top+first.row)
			app = releaseMouse(app, left+last.left+ansi.StringWidth(last.text[:end]), top+last.row)
			if got := app.selectedText(); got != want {
				t.Fatalf("copied = %q, want %q", got, want)
			}
		})
	}
}

func TestTextSelectionMarkdownTableSource(t *testing.T) {
	t.Parallel()
	const content = "| PR | Notes |\n| --- | --- |\n| [avail #54](https://github.com/knu/avail/pull/54) | **bold** and `code` tail |"
	for _, width := range []int{45, 100} {
		for _, selected := range []string{"avail #54", "bold", "code", "tail"} {
			if width == 45 && selected == "avail #54" {
				selected = "#54"
			}
			t.Run(fmt.Sprintf("width=%d/%s", width, selected), func(t *testing.T) {
				app := setupPrivateAppWithDoc(t, content)
				app.width, app.height = width, 30
				app.recalculateLayout()
				app.rebuildContent()
				for index, span := range app.contentLayout.textSpans {
					start := strings.Index(span.text, selected)
					if start < 0 {
						continue
					}
					if table := app.horizontalBlockAtLine(span.ref.line); table != nil {
						x := span.left - table.left + table.window.offset + ansi.StringWidth(span.text[:start])
						end := x + ansi.StringWidth(selected)
						app.scrollHorizontalBlock(*table, table.window.reveal(x, end)-table.window.offset)
						span = app.contentLayout.textSpans[index]
					}
					left, top, _, _ := app.contentBounds()
					app = pressMouse(app, left+span.left+ansi.StringWidth(span.text[:start]), top+span.row)
					app = releaseMouse(app, left+span.left+ansi.StringWidth(span.text[:start+len(selected)]), top+span.row)
					want := selected
					switch selected {
					case "avail #54":
						want = "[avail #54](https://github.com/knu/avail/pull/54)"
					case "#54":
						want = "[#54](https://github.com/knu/avail/pull/54)"
					case "bold":
						want = "**bold**"
					case "code":
						want = "`code`"
					}
					if got := app.selectedText(); got != want {
						t.Fatalf("copied = %q, want %q", got, want)
					}
					return
				}
				t.Fatalf("text %q not found", selected)
			})
		}
	}
}

func TestTextSelectionSplitUsesBeforeMarkdownContext(t *testing.T) {
	patch := "diff --git a/f.md b/f.md\n--- a/f.md\n+++ b/f.md\n@@ -1,5 +1,5 @@\n-```\n+text\n `code`\n-```\n+text\n \n tail\n"
	app := patchApp(t, patch)
	app.split = true
	app.rebuildContent()
	var span contentTextSpan
	for _, candidate := range app.contentLayout.textSpans {
		if candidate.column == 0 && candidate.text == "`code`" {
			span = candidate
			break
		}
	}
	if span.text == "" {
		t.Fatal("missing literal before-side code")
	}
	left, top, _, _ := app.contentBounds()
	y := top + span.row - app.contentViewport.YOffset()
	app = pressMouse(app, left+span.left+1, y)
	app = releaseMouse(app, left+span.left+5, y)
	if got := app.selectedText(); got != "code" {
		t.Fatalf("copied = %q, want literal code body without unselected backquotes", got)
	}
}

func TestMarkdownRuleSelectionIsAtomic(t *testing.T) {
	previous := terminalIsDark
	initAdaptiveStyles(true)
	t.Cleanup(func() { initAdaptiveStyles(previous) })
	for _, tc := range []struct {
		name                           string
		startLine, start, endLine, end int
		want                           string
	}{
		{"inside", 3, 8, 3, 16, "---"},
		{"reverse", 3, 16, 3, 8, "---"},
		{"ending on rule", 1, 2, 3, 16, "fore\n\n---"},
		{"starting on rule", 3, 8, 5, 3, "---\n\nAft"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := setupAppWithDoc(t, "Before\n\n---\n\nAfter")
			app.width, app.height = 100, 30
			app.recalculateLayout()
			app.rebuildContent()
			find := func(line int) contentTextSpan {
				for _, span := range app.contentLayout.textSpans {
					if span.ref.line == line {
						return span
					}
				}
				t.Fatalf("missing line %d", line)
				return contentTextSpan{}
			}
			start, end, rule := find(tc.startLine), find(tc.endLine), find(3)
			left, top, _, _ := app.contentBounds()
			app = pressMouse(app, left+start.left+tc.start, top+start.row)
			app = moveMouse(app, left+end.left+tc.end, top+end.row)
			app = releaseMouse(app, left+end.left+tc.end, top+end.row)
			if got := app.selectedText(); got != tc.want {
				t.Fatalf("copied %q, want %q", got, tc.want)
			}
			rows := uv.NewStyledString(app.contentViewport.GetContent()).Lines(ansi.GraphemeWidth)
			for _, cell := range rows[rule.row][rule.left : rule.left+ansi.StringWidth(rule.text)] {
				if !sameColor(cell.Style.Bg, textSelectionBg.GetBackground()) {
					t.Fatal("rule is only partially highlighted")
				}
			}
		})
	}
}
