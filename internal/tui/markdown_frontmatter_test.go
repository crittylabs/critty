package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/charmbracelet/x/ansi"

	gitpkg "github.com/crittylabs/critty/v3/internal/git"
	"github.com/crittylabs/critty/v3/internal/icons"
)

func TestMarkdownFrontmatterFlowValues(t *testing.T) {
	const source = "---\nchanges: {files: 9, additions: 286, deletions: 1, commits: 2}\n" +
		"checks: {note: queued, label: '42', nested: {success: 6, ratio: 1.5}, enabled: true}\n---\n"
	parsed := parseMarkdownSource(strings.Split(source, "\n"), nil)
	for row, values := range [][]struct {
		value string
		kind  chroma.TokenType
	}{
		{{"9", chroma.LiteralNumber}, {"286", chroma.LiteralNumber}, {"1", chroma.LiteralNumber}, {"2", chroma.LiteralNumber}},
		{{"queued", chroma.Literal}, {"'42'", chroma.LiteralString}, {"6", chroma.LiteralNumber}, {"1.5", chroma.LiteralNumber}, {"true", chroma.KeywordConstant}},
	} {
		line := &parsed.lines[row+1]
		for _, value := range values {
			if !slices.ContainsFunc(line.tokens, func(token markdownToken) bool {
				return token.text == value.value && token.syntax == value.kind
			}) {
				t.Errorf("value %q on %q lacks style %v", value.value, line.source, value.kind)
			}
		}
		if got := ansi.Strip(line.render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)); got != line.source {
			t.Errorf("flow mapping source = %q, want %q", got, line.source)
		}
	}
}

func TestMarkdownFrontmatterLabel(t *testing.T) {
	for _, tc := range []struct {
		symbols icons.Set
		label   string
	}{
		{icons.Plain, "╭─── frontmatter ─"},
		{icons.Nerd, "╭── frontmatter ─"},
	} {
		app := setupPrivateAppWithDoc(t, "---\ntitle: Example\n...\n# Body\n")
		app.icons, app.tab().symbols = tc.symbols, tc.symbols
		app.viewMode = true
		app, _ = updateApp(app, tea.WindowSizeMsg{Width: 65, Height: 24})
		rows := strings.Split(ansi.Strip(app.contentViewport.GetContent()), "\n")
		if opening := rows[app.contentLayout.lineRanges[1].start]; !strings.Contains(opening, tc.label) {
			t.Fatalf("opening rule = %q, want %q", opening, tc.label)
		}
		if closing := rows[app.contentLayout.lineRanges[3].start]; strings.Contains(closing, "frontmatter") {
			t.Fatalf("closing rule has a label: %q", closing)
		}
		if len(app.contentLayout.codeCopyButtons) != 1 {
			t.Fatalf("frontmatter copy buttons = %v", app.contentLayout.codeCopyButtons)
		}
		rect := app.contentLayout.codeCopyButtons[0].rect
		x, y := contentScreenPoint(app, rect.left, rect.top)
		app, cmd := clickMouseCmd(app, x, y)
		assertCopiedText(t, app, cmd, "title: Example\n")
		app = pressAltKey(app, 'u')
		if raw := ansi.Strip(app.contentViewport.GetContent()); !strings.Contains(raw, "---") || strings.Contains(raw, "frontmatter") {
			t.Fatalf("source view changed the opening delimiter: %q", raw)
		}
	}
}

func TestMarkdownFrontmatter(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			previous := terminalIsDark
			terminalIsDark = dark
			t.Cleanup(func() { terminalIsDark = previous })
			for _, closing := range []string{"---", "..."} {
				source := "---\ntitle: '**literal** &amp;'\nenabled: true\ncount: 42\n# Metadata\ndescription: |\n  ## Literal heading\n  [label](https://example.org)\ntags: [one, two]\n" + closing + "\n# Body\n\n**bold**"
				parsed := parseMarkdownSource(strings.Split(source, "\n"), nil)
				wantHeadings := []outlineHeading{{line: 11, level: 1, label: "Body"}}
				if !reflect.DeepEqual(outlineHeadings(parsed.headings), wantHeadings) {
					t.Fatalf("headings = %#v, want %#v", parsed.headings, wantHeadings)
				}
				for i := range 10 {
					line := &parsed.lines[i]
					rendered := line.render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)
					if got := ansi.Strip(rendered); got != line.source {
						t.Fatalf("line %d = %q, want %q", i+1, got, line.source)
					}
					if i == 1 && rendered == line.source {
						t.Fatal("YAML key and string have no syntax highlighting")
					}
					if got := line.sourceOffset(len(line.source), true); got != len(line.source) {
						t.Fatalf("line %d source end = %d", i+1, got)
					}
				}
				if got := ansi.Strip(parsed.lines[12].render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)); got != "bold" {
					t.Fatalf("body rendering = %q", got)
				}
				inline := []gitpkg.InlineSegment{{Content: "title: "}, {Content: "'**literal** &amp;'", Changed: true}}
				got := parsed.lines[1].render(inline, diffCommonTextBg, diffAddedTextBg, nil)
				if ansi.Strip(got) != parsed.lines[1].source || !strings.Contains(got, bgToAnsi(diffAddedTextBg.GetBackground())) {
					t.Fatalf("word diff lost source or changed background: %q", got)
				}
			}
		})
	}
}

func TestMarkdownFrontmatterBoundaries(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, source string
		known        map[int]bool
		want         int
	}{
		{"empty", "", nil, 0},
		{"unclosed", "---\ntitle: value", nil, 0},
		{"body separator", "Intro\n---\ntitle: value\n---", nil, 0},
		{"indented", " ---\ntitle: value\n---", nil, 0},
		{"patch gap", "---\ntitle: value\n---", map[int]bool{1: true, 3: true}, 0},
		{"unknown start", "---\ntitle: value\n---", map[int]bool{2: true, 3: true}, 0},
		{"complete patch", "---\ntitle: value\n---", map[int]bool{1: true, 2: true, 3: true}, 3},
		{"empty metadata", "---\n---", nil, 2},
		{"CRLF and trailing space", "---\r\ntitle: value\r\n--- \t\r", nil, 3},
		{"BOM", "\ufeff---\ntitle: value\n---", nil, 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lines := strings.Split(tt.source, "\n")
			parsed := &markdownSource{source: tt.source, lines: make([]markdownLine, len(lines)), offsets: make([]int, len(lines))}
			for i, line := range lines {
				parsed.lines[i].source = line
				if i > 0 {
					parsed.offsets[i] = parsed.offsets[i-1] + len(lines[i-1]) + 1
				}
			}
			if got := parsed.parseFrontmatter(tt.known); got != tt.want {
				t.Fatalf("frontmatter end = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestMarkdownFrontmatterOutlineView(t *testing.T) {
	const source = "---\ntitle: Example\n# Metadata\n---\n# Body\n\nText\n"
	app := outlineTestApp(t, source)
	if want := []outlineHeading{{line: 5, level: 1, label: "Body"}}; !reflect.DeepEqual(outlineHeadings(app.outline.rows), want) {
		t.Fatalf("outline rows = %#v, want %#v", app.outline.rows, want)
	}
	view := ansi.Strip(app.contentViewport.GetContent())
	for _, text := range []string{"title: Example", "# Metadata", "█ Body"} {
		if !strings.Contains(view, text) {
			t.Fatalf("document view lost %q: %q", text, view)
		}
	}
}

func TestMarkdownFrontmatterStateLabels(t *testing.T) {
	const source = "---\nstate: 'open'\nchecks: {state: \"pending\"}\n---\n"
	parsed := parseMarkdownWithSyntax(strings.Split(source, "\n"), nil, nil, icons.Nerd).lines
	previous := terminalIsDark
	t.Cleanup(func() { terminalIsDark = previous })
	for _, dark := range []bool{false, true} {
		terminalIsDark = dark
		for _, tc := range []struct {
			row, offset int
			state       string
		}{{1, 8, "open"}, {2, 17, "pending"}} {
			line := &parsed[tc.row]
			rendered := line.render(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil)
			plain := line.source[:tc.offset-1] + "" + tc.state + "" + line.source[tc.offset+len(tc.state)+1:]
			badge := yamlStateStyle(tc.state)
			if ansi.Strip(rendered) != plain || !strings.Contains(rendered, badge.Render(tc.state)) || badge.GetForeground() != lipgloss.Color("#FFFFFF") || badge.GetBold() {
				t.Errorf("dark=%t: YAML state badge = %q", dark, rendered)
			}
			if got := line.sourceOffset(tc.offset+len(""), false); got != tc.offset+1 {
				t.Errorf("state label source offset = %d, want %d", got, tc.offset+1)
			}
			raw := line.renderTokens(nil, lipgloss.NewStyle(), lipgloss.NewStyle(), nil, true)
			if ansi.Strip(raw) != line.source || strings.Contains(raw, badge.Render(tc.state)) {
				t.Errorf("dark=%t: source view state = %q", dark, raw)
			}
		}
	}
}

func TestMarkdownFrontmatterIssueAndPRStates(t *testing.T) {
	for _, tc := range []struct {
		name, path, reason, want string
	}{
		{"completed issue", "issues/1", "state_reason: completed\n", "issue_completed"},
		{"not planned issue", "issues/1", "state_reason: not_planned\n", "not_planned"},
		{"duplicate issue", "issues/1", "stateReason: duplicate\n", "duplicate"},
		{"closed PR", "pull/1", "", "closed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const prefix = "---\nurl: https://github.com/example/project/"
			source := prefix + tc.path + "\nstate: closed\n" + tc.reason + "checks: {state: completed}\n---\n"
			doc := parseMarkdownSource(strings.Split(source, "\n"), nil)
			state := doc.lines[2].tokens
			if !slices.ContainsFunc(state, func(token markdownToken) bool { return token.text == "closed" && token.yamlState == tc.want }) {
				t.Errorf("closed state did not use %q: %+v", tc.want, state)
			}
			check := doc.lines[3+strings.Count(tc.reason, "\n")].tokens
			if !slices.ContainsFunc(check, func(token markdownToken) bool { return token.text == "completed" && token.yamlState == "completed" }) {
				t.Errorf("check state lost its own color: %+v", check)
			}
		})
	}
}

func TestMarkdownFrontmatterGitHubStatePalette(t *testing.T) {
	for _, tc := range []struct {
		states      []string
		light, dark string
	}{
		{strings.Fields("open reopened success approved"), "#1F883D", "#238636"},
		{strings.Fields("closed failure error action_required timed_out startup_failure changes_requested"), "#CF222E", "#DA3633"},
		{strings.Fields("merged issue_completed"), "#8250DF", "#8957E5"},
		{strings.Fields("pending expected queued in_progress waiting requested"), "#9A6700", "#9E6A03"},
		{strings.Fields("draft unavailable not_planned duplicate completed cancelled neutral skipped stale commented dismissed"), "#59636E", "#656C76"},
	} {
		for _, state := range tc.states {
			for _, dark := range []bool{false, true} {
				previous := terminalIsDark
				terminalIsDark = dark
				want := tc.light
				if dark {
					want = tc.dark
				}
				style := yamlStateStyle(state)
				terminalIsDark = previous
				if style.GetForeground() != lipgloss.Color("#FFFFFF") || style.GetBackground() != lipgloss.Color(want) {
					t.Errorf("state %q dark=%t: got %v on %v, want white on %s", state, dark, style.GetForeground(), style.GetBackground(), want)
				}
			}
		}
	}
}
