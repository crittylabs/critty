package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
)

func modalTextareaKeyMap() textarea.KeyMap {
	bindings := textarea.DefaultKeyMap()
	bindings.InputBegin.SetKeys(append(bindings.InputBegin.Keys(), "alt+shift+,", "alt+shift+<")...)
	bindings.InputEnd.SetKeys(append(bindings.InputEnd.Keys(), "alt+shift+.", "alt+shift+>")...)
	bindings.SelectAll.SetEnabled(false)
	return bindings
}

// editHistoryKey recognizes the shared undo and redo shortcuts.
func editHistoryKey(msg tea.KeyPressMsg) (redo, matched bool) {
	if key.Matches(msg, keys.Redo) {
		return true, true
	}
	return false, key.Matches(msg, keys.Undo)
}

// keyHintNames formats static shortcut hints without changing event names.
var keyHintNames = strings.NewReplacer(
	"ctrl+", "C-", "alt+", "M-", "shift+", "S-",
	"backspace", "DEL", "enter", "RET", "esc", "ESC", "space", "SPC", "tab", "TAB",
)

type keyMap struct {
	Undo             key.Binding
	Redo             key.Binding
	Quit             key.Binding
	Tab              key.Binding
	Up               key.Binding
	Down             key.Binding
	SelectVertical   key.Binding
	SelectHorizontal key.Binding
	HalfPageUp       key.Binding
	HalfPageDown     key.Binding
	PageUp           key.Binding
	PageDown         key.Binding
	Top              key.Binding
	Bottom           key.Binding
	NextComment      key.Binding
	PrevComment      key.Binding
	Cancel           key.Binding
	CancelSelection  key.Binding
	Confirm          key.Binding
	CaretMode        key.Binding
	VisualMode       key.Binding
	Copy             key.Binding
	HorizontalLeft   key.Binding
	HorizontalRight  key.Binding
	HorizontalStart  key.Binding
	HorizontalEnd    key.Binding
	PrevTab          key.Binding
	NextTab          key.Binding
	NextChange       key.Binding
	PrevChange       key.Binding
	Resolve          key.Binding
	ResolveNext      key.Binding
	NextUnresolved   key.Binding
	PrevUnresolved   key.Binding
	CommentDisplay   key.Binding
	OpenAll          key.Binding
	Reload           key.Binding
	Watch            key.Binding
	IgnoreWhitespace key.Binding
	RoundScope       key.Binding
	CommitPicker     key.Binding
	Split            key.Binding
	MarkdownSource   key.Binding
	Images           key.Binding
	Delete           key.Binding
	FileComment      key.Binding
	FormList         key.Binding
	Help             key.Binding
	EditConfig       key.Binding
	FileTree         key.Binding
	ResizePane       key.Binding

	TreeExpandAll        key.Binding
	TreeExpandBranch     key.Binding
	TreeCollapseBranch   key.Binding
	TreeCollapseSiblings key.Binding
	TreeDescendLevel     key.Binding
	TreeAscendLevel      key.Binding
	TreeParent           key.Binding
	TreeLimitLevel       key.Binding
	ScrollLeft           key.Binding
	ScrollRight          key.Binding
	TreeLeft             key.Binding
	TreeRight            key.Binding
}

var keys = keyMap{
	Undo:             key.NewBinding(key.WithKeys("ctrl+/", "ctrl+_", "ctrl+z", "alt+z"), key.WithHelp("C-/ · C-_ · C-z · M-z", "undo")),
	Redo:             key.NewBinding(key.WithKeys("alt+_", "alt+shift+-", "alt+shift+_", "alt+Z", "alt+shift+z", "alt+shift+Z"), key.WithHelp("M-_ · M-Z", "redo")),
	Quit:             key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
	Tab:              key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "toggle sidebar")),
	Up:               key.NewBinding(key.WithKeys("up", "k", "ctrl+p"), key.WithHelp("k/C-p", "up")),
	Down:             key.NewBinding(key.WithKeys("down", "j", "ctrl+n"), key.WithHelp("j/C-n", "down")),
	SelectVertical:   key.NewBinding(key.WithKeys("shift+up", "shift+down")),
	SelectHorizontal: key.NewBinding(key.WithKeys("shift+left", "shift+right")),
	HalfPageUp:       key.NewBinding(key.WithKeys("ctrl+u"), key.WithHelp("C-u", "half page up")),
	HalfPageDown:     key.NewBinding(key.WithKeys("ctrl+d"), key.WithHelp("C-d", "half page down")),
	PageUp:           key.NewBinding(key.WithKeys("alt+v", "pgup"), key.WithHelp("M-v/PgUp", "page up")),
	PageDown:         key.NewBinding(key.WithKeys("ctrl+v", "pgdown"), key.WithHelp("C-v/PgDn", "page down")),
	Top:              key.NewBinding(key.WithKeys("g", "home", "<", "alt+<", "alt+shift+,", "alt+shift+<"), key.WithHelp("</M-<", "file top")),
	Bottom:           key.NewBinding(key.WithKeys("G", "end", ">", "alt+>", "alt+shift+.", "alt+shift+>"), key.WithHelp(">/M->", "file bottom")),
	NextUnresolved:   key.NewBinding(key.WithKeys("}"), key.WithHelp("}", "next unresolved thread/required form")),
	PrevUnresolved:   key.NewBinding(key.WithKeys("{"), key.WithHelp("{", "prev unresolved thread/required form")),
	NextComment:      key.NewBinding(key.WithKeys("]"), key.WithHelp("]", "next thread/form item")),
	PrevComment:      key.NewBinding(key.WithKeys("["), key.WithHelp("[", "prev thread/form item")),
	Cancel:           key.NewBinding(key.WithKeys("esc"), key.WithHelp("ESC", "cancel")),
	CancelSelection:  key.NewBinding(key.WithKeys("ctrl+c", "ctrl+g"), key.WithHelp("C-c/C-g", "cancel selection")),
	Confirm:          key.NewBinding(key.WithKeys("enter"), key.WithHelp("RET", "confirm")),
	CaretMode:        key.NewBinding(key.WithKeys("f7", "shift+enter"), key.WithHelp("F7/S-RET", "toggle caret browsing")),
	VisualMode:       key.NewBinding(key.WithKeys("v", "ctrl+space", "ctrl+@", "ctrl+shift+@", "ctrl+shift+2"), key.WithHelp("v/C-SPC/C-@", "select lines")),
	Copy:             key.NewBinding(key.WithKeys("alt+w", "Y"), key.WithHelp("M-w/Y", "copy content")),
	HorizontalLeft:   key.NewBinding(key.WithKeys("left", "h", "ctrl+b"), key.WithHelp("h/C-b", "scroll left")),
	HorizontalRight:  key.NewBinding(key.WithKeys("right", "l", "ctrl+f"), key.WithHelp("l/C-f", "scroll right")),
	HorizontalStart:  key.NewBinding(key.WithKeys("ctrl+a", "^"), key.WithHelp("C-a/^", "scroll to left edge")),
	HorizontalEnd:    key.NewBinding(key.WithKeys("ctrl+e", "$"), key.WithHelp("C-e/$", "scroll to right edge")),
	PrevTab:          key.NewBinding(key.WithKeys("shift+tab", "alt+{", "alt+shift+[", "alt+shift+{"), key.WithHelp("S-TAB/M-{", "previous file")),
	NextTab:          key.NewBinding(key.WithKeys("tab", "alt+}", "alt+shift+]", "alt+shift+}"), key.WithHelp("TAB/M-}", "next file")),
	NextChange:       key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "next hunk/item")),
	PrevChange:       key.NewBinding(key.WithKeys("N"), key.WithHelp("N", "prev hunk/item")),
	Resolve:          key.NewBinding(key.WithKeys("r", "space", " "), key.WithHelp("r/SPC", "resolve/unresolve")),
	ResolveNext:      key.NewBinding(key.WithKeys("R"), key.WithHelp("R", "resolve and go to next")),
	CommentDisplay:   key.NewBinding(key.WithKeys("V"), key.WithHelp("V", "toggle reading view")),
	OpenAll:          key.NewBinding(key.WithKeys("O"), key.WithHelp("O", "open all / default")),
	Reload:           key.NewBinding(key.WithKeys("f5", "alt+r"), key.WithHelp("F5/M-r", "reload")),
	Watch:            key.NewBinding(key.WithKeys("W", "shift+w", "shift+W", "shift+f5", "alt+R", "alt+shift+r", "alt+shift+R"), key.WithHelp("W/S-F5/M-R", "watch")),
	IgnoreWhitespace: key.NewBinding(key.WithKeys("W", "shift+w", "shift+W"), key.WithHelp("W", "ignore whitespace")),
	CommitPicker:     key.NewBinding(key.WithKeys("C", "shift+c", "shift+C"), key.WithHelp("C", "choose commit")),
	RoundScope:       key.NewBinding(key.WithKeys("D", "shift+d", "shift+D"), key.WithHelp("D", "choose diff scope and display modes")),
	Split:            key.NewBinding(key.WithKeys("S", "shift+s", "shift+S"), key.WithHelp("S", "toggle split diff")),
	MarkdownSource:   key.NewBinding(key.WithKeys("alt+u"), key.WithHelp("M-u", "toggle Markdown source")),
	Images:           key.NewBinding(key.WithKeys("I", "alt+i"), key.WithHelp("I/M-i", "show/hide image, math, and Mermaid previews")),
	Delete:           key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "delete comment")),
	FileComment:      key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "comment on file")),
	FormList:         key.NewBinding(key.WithKeys("F"), key.WithHelp("F", "answers and changes")),
	Help:             key.NewBinding(key.WithKeys("alt+?", "alt+shift+/", "alt+shift+?"), key.WithHelp("M-?", "help")),
	EditConfig:       key.NewBinding(key.WithKeys("alt+,"), key.WithHelp("M-,", "edit configuration")),
	FileTree:         key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "switch sidebar view")),
	ResizePane:       key.NewBinding(key.WithKeys("|", "shift+\\", "shift+|"), key.WithHelp("| · C-x w", "resize focused pane")),

	TreeExpandAll:        key.NewBinding(key.WithKeys("{", "shift+[", "shift+{"), key.WithHelp("{", "expand all branches")),
	TreeExpandBranch:     key.NewBinding(key.WithKeys("["), key.WithHelp("[", "expand the focused branch and its descendants")),
	TreeCollapseBranch:   key.NewBinding(key.WithKeys("]"), key.WithHelp("]", "collapse the focused branch and its descendants")),
	TreeCollapseSiblings: key.NewBinding(key.WithKeys("}", "shift+]", "shift+}"), key.WithHelp("}", "collapse sibling branches of the focused row and its ancestors")),
	TreeDescendLevel:     key.NewBinding(key.WithKeys("+", "shift+=", "shift++"), key.WithHelp("+", "show all branches through the next level and move to the first child")),
	TreeAscendLevel:      key.NewBinding(key.WithKeys("-"), key.WithHelp("-", "move up one level and hide deeper rows in other branches")),
	TreeParent:           key.NewBinding(key.WithKeys("backspace", "ctrl+h"), key.WithHelp("Backspace/C-h", "move to the parent branch")),
	TreeLimitLevel:       key.NewBinding(key.WithKeys("="), key.WithHelp("=", "limit other branches to the current level")),
	ScrollLeft:           key.NewBinding(key.WithKeys("(", "shift+(", "shift+9"), key.WithHelp("(", "scroll left")),
	ScrollRight:          key.NewBinding(key.WithKeys(")", "shift+)", "shift+0"), key.WithHelp(")", "scroll right")),
	TreeLeft:             key.NewBinding(key.WithKeys("h", "ctrl+b", "left"), key.WithHelp("h/C-b/←", "collapse the branch or go to its parent")),
	TreeRight:            key.NewBinding(key.WithKeys("l", "ctrl+f", "right"), key.WithHelp("l/C-f/→", "expand the branch or go to its first child")),
}
