// Package icons selects Nerd Font glyphs with caller-owned portable fallbacks.
package icons

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type Set bool

const (
	Plain Set = false
	Nerd  Set = true
)

type Kind uint8

const (
	FolderClosed Kind = iota
	FolderOpen
	File
	Code
	Binary
	Image
	Config
	JSON
	Markdown
	Go
	Python
	Rust
	Ruby
	JavaScript
	TypeScript
	Shell
	C
	CPP
	Java
	HTML
	CSS
	Added
	Modified
	Removed
	Renamed
	Comment
	CommentResolved
	CommentDiscussion
	LocalDiscussion
	SwitchTabs
	Unchecked
	Checked
	Warning
	Outline
	Function
	Method
	Class
	Struct
	Interface
	Enum
	Namespace
	Constant
	Variable
	Heading
	Project
	Branch
	Watch
	Copy
	Edit
	Back
	Forward
	Close
	Send
	Save
	External
	GoTo
	Delete
	Suggest
	RadioUnchecked
	RadioChecked
	Mixed
	Check
	TabLeft
	TabRight
	RestrictedLeft
	Info
	Flame
	Question
	Error
	Bug
	List
	Quote
	Clipboard
	Report
	Bolt
	Stop
	LinkExternal
	AddComment
	Host
	Exit
	UnifiedDiff
	SplitDiff
	ExpandUp
	ExpandDown
	Diff
	Staged
	Unstaged
	Topic
	DividerLeft
	DividerRight
	DividerSlash
	PillLeft
	PillRight
	Commit
	Line
	CloudOutline
	CloudOffOutline
	WeatherSunny
	WeatherCloudyAlert
	Lock
	MoveVertical
	MoveFourDirections
	FenceCopy
	MarkdownImage
	EndOfFile
	Story
	Search
	SearchCase
	SearchSmartCase
	SearchScope
	SearchCancel
	LinkCopy
	ListFlat
	QuoteBacklink
	ToggleOff
	ToggleOn
	Unavailable
	GitHub
	AngleRight
	AngleDown
	BookmarkEnd
	ArrowRight
	ArrowUp
	ArrowDown
	Calendar
	Star
	Location
	Bookmark
	Pin
	Unpinned
	Lightbulb
	Plus
	Minus
	Cash
	Key
	Trophy
	CheckboxProgress
	CheckboxCancelled
	PlayCircle
	SortAscending
	SortDescending
	Symlink
	Eye
	EyeOff
)

// Codepoints from Nerd Fonts v3.4.0's glyphnames.json.
var glyphs = [...]string{
	Symlink: "\uf481",
	// The bars grow from top to bottom in md-sort_reverse_variant.
	SortAscending: "\U000f033c", SortDescending: "\U000f04bf",
	ArrowRight: "\uea9c", ArrowUp: "\ueaa1", ArrowDown: "\uea9a",
	Calendar: "\ueab0", Star: "\ueb59", Location: "\ueb1a", Bookmark: "\ueaa5",
	Pin: "\U000f0403", Unpinned: "\U000f0931",
	Lightbulb: "\uea61", Plus: "\uea60", Minus: "\ueb3b", Cash: "\U000f0116",
	Key: "\ueb11", Trophy: "\U000f053a",
	CheckboxProgress: "\U000f0856", CheckboxCancelled: "\U000f06f2",
	PlayCircle:   "\uf01d",
	FolderClosed: "\uea83", FolderOpen: "\ueaf7", File: "\uea7b", Code: "\ueae9",
	Binary: "\ueae8", Image: "\ueaea", Config: "\ue615", JSON: "\ue60b",
	Markdown: "\uf48a", Go: "\ue627", Python: "\ue73c", Rust: "\ue7a8",
	Ruby: "\ue739", JavaScript: "\ue781", TypeScript: "\ue628", Shell: "\ue691",
	C: "\ue649", CPP: "\ue646", Java: "\ue66d", HTML: "\ue60e", CSS: "\ue614",
	Added: "\ueadc", Modified: "\ueade", Removed: "\ueadf", Renamed: "\ueae0",
	Comment: "\uea6b", CommentDiscussion: "\ueac7", LocalDiscussion: "\U000f07f7", SwitchTabs: "\uf0ec",
	CommentResolved: "\U000f017f",
	Unchecked:       "\U000f0131", Checked: "\U000f0132", Warning: "\uea6c", Outline: "\ueb86",
	Function: "\U000f0295", Method: "\uea8c", Class: "\ueb5b", Struct: "\uea91",
	Interface: "\ueb61", Enum: "\uea95", Namespace: "\uea8b", Constant: "\ueb5d",
	Variable: "\uea88", Heading: "\uf48a",
	Project: "\ueb30", Branch: "\uf418", Watch: "\uea70",
	Copy: "\uebcc", Edit: "\uea73", Back: "\uea9b", Forward: "\uea9c", Close: "\uea76",
	Send: "\uec0f", Save: "\ueb4b", External: "\ueb14", GoTo: "\uea94", Delete: "\uea81", Suggest: "\uea61",
	RadioUnchecked: "\U000f0130", RadioChecked: "\U000f043e", Mixed: "\U000f0856", Check: "\ueab2",
	TabLeft: "\ue0b2", TabRight: "\ue0b0", RestrictedLeft: "\ue0d7",
	Info: "\uea74", Flame: "\ueaf2", Question: "\ueb32", Error: "\uea87",
	Bug: "\ueaaf", List: "\ueb17", Quote: "\ueb33", Clipboard: "\ueac0",
	Report: "\uf50a", Bolt: "\U000f140b", Stop: "\uf46e",
	LinkExternal: "\uf465", AddComment: "\uf0fe",
	Host: "\uebc8", Exit: "\U000f0206",
	UnifiedDiff: "\U000f0bcb", SplitDiff: "\ueb56",
	ExpandUp: "\U000f0799", ExpandDown: "\U000f0796",
	Commit: "\uf172", Diff: "\uf440", Staged: "\uebd4", Unstaged: "\uebd2", Topic: "\uf412",
	DividerLeft: "\ue0b3", DividerRight: "\ue0b1", DividerSlash: "\ue0bb",
	PillLeft: "\ue0b6", PillRight: "\ue0b4",
	Line: "\ue0a1",

	CloudOutline: "\U000f0163", CloudOffOutline: "\U000f0164",
	WeatherSunny: "\U000f0599", WeatherCloudyAlert: "\U000f0f2f",
	Lock:         "\uf456",
	MoveVertical: "\U000f09c8", MoveFourDirections: "\uf0b2",
	FenceCopy:       "\uf0c5",
	MarkdownImage:   "\uf03e",
	EndOfFile:       "\uf05e",
	Story:           "\uf405",
	Search:          "\uea6d",
	SearchCase:      "\U000f0b34",
	SearchSmartCase: "\U000f0b36",
	SearchScope:     "\U000f0b4e",
	SearchCancel:    "\uf0e2",
	LinkCopy:        "\uf0c1",
	ListFlat:        "\ueb84",
	QuoteBacklink:   "\uf101",
	ToggleOff:       "\uf204",
	ToggleOn:        "\uf205",
	Eye:             "\U000f0208",
	EyeOff:          "\U000f06d1",
	Unavailable:     "\ueabd",
	GitHub:          "\U000f02a4",
	AngleRight:      "\uf105",
	AngleDown:       "\uf107",
	BookmarkEnd:     "\ue0d2",
}

// Glyph reserves two cells for Nerd Font glyphs, which may overhang one cell.
// Buttons, gutter markers, tab edges, and portable fallbacks keep their width.
func (s Set) Glyph(kind Kind, fallback string) string {
	if !s || int(kind) >= len(glyphs) {
		return fallback
	}
	switch kind {
	case Close, AddComment, TabLeft, TabRight, RestrictedLeft, DividerLeft, DividerRight, DividerSlash, PillLeft, PillRight, Lock, MoveVertical, MoveFourDirections, FenceCopy, MarkdownImage, EndOfFile, QuoteBacklink, ExpandUp, ExpandDown, BookmarkEnd, Pin, Unpinned, SortAscending, SortDescending:
		return glyphs[kind]
	}
	return glyphs[kind] + " "
}

func (s Set) CommentBubble() string {
	return s.Glyph(Comment, "💬")
}

func (s Set) ResolvedComment() string {
	return s.Glyph(CommentResolved, "✅")
}

// Checkbox uses the same checked and unchecked marks in forms and menus.
func (s Set) Checkbox(checked bool) string {
	if checked {
		return s.Glyph(Checked, "✓")
	}
	return s.Glyph(Unchecked, "☐")
}

// Edge returns a single cell with its fill on the side facing the label.
func (s Set) Edge(kind Kind) string {
	switch kind {
	case TabLeft, PillLeft, RestrictedLeft:
		return s.Glyph(kind, "▐")
	case TabRight, PillRight:
		return s.Glyph(kind, "▌")
	}
	return ""
}

// IsTabEdge identifies shapes painted with a tab's background color.
func IsTabEdge(glyph string) bool {
	return glyph == Nerd.Edge(TabLeft) || glyph == Nerd.Edge(TabRight) || glyph == Nerd.Edge(PillLeft) || glyph == Nerd.Edge(PillRight) || glyph == Plain.Edge(TabLeft) || glyph == Plain.Edge(TabRight)
}

func (s Set) EOF() string {
	return s.Glyph(EndOfFile, "∅")
}

func (s Set) Trash() string {
	return s.Glyph(Delete, "🗑️")
}

func (s Set) Label(kind Kind, label string) string {
	if !s {
		return label
	}
	return s.Join(s.Glyph(kind, ""), label)
}

// Join places a label after a two-cell Nerd Font field or a portable separator.
// The glyph may already contain ANSI styling.
func (s Set) Join(glyph, label string) string {
	gap := " "
	if s {
		gap = strings.Repeat(" ", max(0, 2-ansi.StringWidth(glyph)))
	}
	return glyph + gap + label
}
