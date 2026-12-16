package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/crittylabs/critty/v3/internal/icons"
)

// These tests flip the shared switch, so they do not run in parallel.
func restoreSmartCase(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { smartCase = true })
}

func TestSmartCaseDecidesCaseSensitivity(t *testing.T) {
	restoreSmartCase(t)
	for _, tc := range []struct {
		smart, fold bool
		query       string
		sensitive   bool
		ripgrep     []string
	}{
		{true, false, "word", false, []string{"--smart-case"}},
		{true, false, "Word", true, []string{"--smart-case"}},
		{false, false, "word", true, nil},
		{false, false, "Word", true, nil},
		{true, true, "Word", false, []string{"-i"}},
		{false, true, "word", false, []string{"-i"}},
	} {
		smartCase = tc.smart
		options := isearchOptions{caseFold: tc.fold}
		if got := options.caseSensitive(tc.query); got != tc.sensitive || !slices.Equal(options.ripgrepCase(), tc.ripgrep) {
			t.Errorf("smart %t, fold %t, %q: sensitive %t, ripgrep %v", tc.smart, tc.fold, tc.query, got, options.ripgrepCase())
		}
	}
}

func TestSmartCaseSwitch(t *testing.T) {
	restoreSmartCase(t)
	off := false
	_ = NewApp("", AppConfig{SmartCase: &off})
	if smartCase {
		t.Fatal("smart_case = false left the switch on")
	}
	smartCase = true

	app := setupPrivateAppWithDoc(t, "Alpha\nalpha\nALPHA\nbeta\n")
	app, _ = updateApp(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	app.tab().cursorLine = 1
	// M-s s flips the switch outside a search, and any other key cancels.
	app = pressAltKey(app, 's')
	if got := ansi.Strip(app.renderFooter()); !strings.Contains(got, "M-s · s SmartCase") {
		t.Fatalf("prefix guide = %q", got)
	}
	if app = pressKey(app, 'x'); !smartCase || app.metaSPending {
		t.Fatal("another key after M-s changed the switch or kept the prefix")
	}
	app = pressKey(pressAltKey(app, 's'), 's')
	if got := ansi.Strip(app.renderFooter()); smartCase || !strings.Contains(got, "SmartCase off") {
		t.Fatalf("after M-s s: smart %t, footer %q", smartCase, got)
	}
	// The footer switch comes first and takes a click.
	_, layout := app.renderReviewScreen()
	rect, lines := layout.rect(buttonSmartCase), layout.rect(buttonLineNumbers)
	if !layout.has(buttonSmartCase) || rect.left >= lines.left {
		t.Fatalf("SmartCase at %+v, Lines at %+v", rect, lines)
	}
	if app = clickMouse(app, rect.left+1, rect.top); !smartCase {
		t.Fatal("clicking the switch did not turn it on")
	}

	// During a search, M-s s searches again under the new rule.
	app = ctrlKey(app, 's')
	app, _ = updateApp(app, tea.PasteMsg{Content: "alpha"})
	folded := app.isearch.count
	app = pressKey(pressAltKey(app, 's'), 's')
	if smartCase || !app.isearch.active || folded != 3 || app.isearch.count != 1 {
		t.Fatalf("smart %t, active %t, matches %d then %d", smartCase, app.isearch.active, folded, app.isearch.count)
	}
	// The case button is a single mark, struck through when case is ignored.
	border := func() string {
		rail, _ := app.isearchBorder(80, 0, "─", footerStyle)
		return rail
	}
	if plain := ansi.Strip(border()); !strings.Contains(plain, "Aa") || strings.Contains(plain, "Aa:") ||
		!strings.Contains(plain, "🔭file") && !strings.Contains(plain, "🔭multi") {
		t.Fatalf("search bar = %q", plain)
	}
	// The mark is plain when matching case, underlined for smart case, and
	// struck through when case is ignored.
	// Smart case underlines the capital alone.
	mark := func() (underlined, struck bool) {
		runes, styles := renderedCells(border())
		i := slices.Index(runes, 'A')
		capital, small := styles[i], styles[i+1]
		return capital.Underline != uv.UnderlineNone && small.Underline == uv.UnderlineNone,
			capital.Attrs&small.Attrs&uv.AttrStrikethrough != 0
	}
	if underlined, struck := mark(); underlined || struck {
		t.Fatalf("matching case: underlined %t, struck %t", underlined, struck)
	}
	app = pressKey(pressAltKey(app, 's'), 's')
	if underlined, struck := mark(); !underlined || struck {
		t.Fatalf("smart case: underlined %t, struck %t", underlined, struck)
	}
	app = pressKey(pressAltKey(app, 's'), 'i')
	if underlined, struck := mark(); !app.isearch.caseFold || underlined || !struck {
		t.Fatalf("ignoring case: underlined %t, struck %t", underlined, struck)
	}
	app = pressKey(app, tea.KeyEscape)

	// The comment editor takes M-s s too; M-. inserts a suggestion there.
	app = pressKey(app, 'f')
	if app = pressKey(pressAltKey(app, 's'), 's'); app.modal != fileCommentModal || smartCase || app.modalTextarea.Value() != "" {
		t.Fatalf("in the editor: modal %v, smart %t, text %q", app.modal, smartCase, app.modalTextarea.Value())
	}
}

func TestCaseMarkWithNerdFont(t *testing.T) {
	base := lipgloss.NewStyle()
	for mode, want := range map[caseMode]string{caseExact: "\U000f0b34 ", caseSmart: "\U000f0b36 ", caseIgnore: "\U000f0b34 "} {
		mark := renderCaseMark(icons.Set(true), base, mode)
		_, styles := renderedCells(mark)
		struck := styles[0].Attrs&styles[len(styles)-1].Attrs&uv.AttrStrikethrough != 0
		if ansi.Strip(mark) != want || struck != (mode == caseIgnore) {
			t.Errorf("mode %d: mark %q, struck through to the space: %t", mode, mark, struck)
		}
	}
}
