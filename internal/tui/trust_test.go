package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/config"
)

func TestTrustPrompt(t *testing.T) {
	for _, tc := range []struct {
		key  rune
		want config.TrustStatus
	}{
		{tea.KeyEnter, config.Unknown},
		{tea.KeyEscape, config.Unknown},
		{'n', config.Untrusted},
		{'y', config.Trusted},
	} {
		p := &trustPrompt{root: "/project", decision: config.Unknown}
		p.Update(tea.PasteMsg{Content: "y"})
		if p.decision != config.Unknown {
			t.Fatal("paste granted trust")
		}
		_, cmd := p.Update(tea.KeyPressMsg{Code: tc.key})
		if cmd == nil || p.decision != tc.want {
			t.Fatalf("key %q: got %s, want %s", tc.key, p.decision, tc.want)
		}
	}
}

func TestTrustPromptMouseAfterResize(t *testing.T) {
	p := &trustPrompt{root: "/project\nname", decision: config.Unknown}
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	p.Update(tea.WindowSizeMsg{Width: 36, Height: 12})
	view, regions := p.layout()
	if !strings.Contains(ansi.Strip(view.Content), `"/project\nname"`) {
		t.Fatal(view.Content)
	}
	for _, r := range regions {
		if r.action.focus == grantTrust {
			p.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: r.rect.left, Y: r.rect.top})
		}
	}
	if p.decision != config.Trusted {
		t.Fatal("click missed Trust")
	}
}
