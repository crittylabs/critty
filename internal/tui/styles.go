package tui

import (
	"fmt"
	"image/color"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/crittylabs/critty/v3/internal/icons"
)

// BrandVersion renders the Critty brand mark followed by the build version,
// as shown in the Help dialog footer, for a dark or light background.
func BrandVersion(version string, dark bool) string {
	ld := lipgloss.LightDark(dark)
	brand := renderBrandFor(dark, ld(lipgloss.BrightWhite, lipgloss.Black))
	if version == "" {
		return brand
	}
	return brand + lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Blue, lipgloss.BrightBlue)).Render(version)
}

func renderBrandFor(dark bool, background color.Color) string {
	ld := lipgloss.LightDark(dark)
	tile := lipgloss.NewStyle().Bold(true).Background(lipgloss.BrightBlack)
	word := lipgloss.NewStyle().Bold(true).
		Foreground(ld(lipgloss.Black, lipgloss.BrightWhite)).
		Background(background)
	return tile.Foreground(lipgloss.Color("#3fb950")).Render(">") +
		tile.Foreground(lipgloss.BrightWhite).Render("_") +
		word.Render(" crit") +
		word.Foreground(ld(lipgloss.Color("#2ea043"), lipgloss.Color("#3fb950"))).Render("ty ")
}

func (m *AppModel) commentAuthorStyle(author string) lipgloss.Style {
	if author == m.author {
		return lipgloss.NewStyle().Foreground(textPrimary)
	}
	colors := [...]color.Color{lipgloss.Cyan, lipgloss.Green, lipgloss.Color("208"), lipgloss.Magenta, lipgloss.Yellow}
	if m.authorColors == nil {
		m.authorColors = make(map[string]int)
	}
	index, ok := m.authorColors[author]
	if !ok {
		index = len(m.authorColors)
		m.authorColors[author] = index
	}
	return lipgloss.NewStyle().Foreground(colors[index%len(colors)])
}

// ANSI 16 named colors — these adapt to the user's terminal color scheme.
// initAdaptiveStyles replaces success and warning with textColors' shades on
// a light background, where the ANSI colors are too pale to read.
var (
	subtle                 = lipgloss.BrightBlack
	accent                 = lipgloss.Magenta
	textColors             = newTextPalette(lipgloss.LightDark(true))
	success    color.Color = lipgloss.Green
	warning    color.Color = lipgloss.Yellow
	// activeAttachmentColor marks the current attachment in the file tree.
	activeAttachmentColor color.Color = lipgloss.Yellow
	muted                             = lipgloss.White // normal white (dimmer than BrightWhite)

	// textPrimary and textSecondary are the foregrounds of emphasized and
	// regular text on the terminal background.  initAdaptiveStyles swaps
	// them for dark colors on a light background.
	textPrimary        color.Color = lipgloss.BrightWhite
	textSecondary      color.Color = muted
	buttonBackground   color.Color = lipgloss.Color("#3a3a3a")
	terminalBackground color.Color = lipgloss.Color("#10141c")

	// terminalIsDark records the background probe's answer for inputs that
	// are created later and pick their default styles from it.
	terminalIsDark = true
	// The first background response initializes styles even when it matches
	// the assumed dark background.  Cached Markdown must see that update.
	markdownPaletteRevision uint64

	commentBorderColor        = lipgloss.BrightBlack
	commentFocusedBorderColor = lipgloss.BrightBlue

	headerProjectBackground = lipgloss.Color("#AA8CBD")
	headerBranchBackground  = lipgloss.Color("#C1A8CE")
	headerBackground        = lipgloss.Color("#D2BDDF")
	headerForeground        = lipgloss.Color("#26182E")
	headerPathCyan          = lipgloss.Color("#00677E")
	headerPathSeparator     = lipgloss.Color("#6A4878")
	headerSelection         = lipgloss.Color("#E89550")

	headerPositionStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#28282B")).
				Background(lipgloss.Color("#CECED0")).
				Bold(true)

	headerStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(headerForeground).
			Background(headerBackground)

	reviewBarStyle = lipgloss.NewStyle().
			Foreground(lipgloss.BrightWhite).
			Background(lipgloss.Red)

	headerPathStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(headerForeground).
			Background(headerBackground)

	commentStyle = lipgloss.NewStyle().
			Foreground(muted).
			PaddingLeft(1)

	commentLineStyle = lipgloss.NewStyle().
				Foreground(subtle)
	threadHeaderStyle = lipgloss.NewStyle().Background(lipgloss.Color("#22252A"))

	footerStyle = lipgloss.NewStyle().
			Foreground(subtle)
	footerNoticeStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#608786"))
	footerErrorStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true)
	footerActionStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#CFD8E3")).
				Background(lipgloss.Color("#26313E")).PaddingLeft(1)
	footerActionDivider color.Color = lipgloss.Color("#7D8A9A")
	unreadDotStyle                  = lipgloss.NewStyle().Foreground(lipgloss.Color("#AA8000"))

	helpKeyStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#9AC4CA")).
			Background(lipgloss.Color("#2C2C2C"))

	footerDescStyle = lipgloss.NewStyle().
			Foreground(muted)

	lineEditorPlaceholderStyle = lipgloss.NewStyle().
					Foreground(muted)

	helpHeadingStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.BrightYellow)

	helpLegendStyle = lipgloss.NewStyle().Foreground(lipgloss.Blue)

	// Search matches keep the default foreground on a colored background.
	isearchMatchStyle   = lipgloss.NewStyle().Bold(true).Background(lipgloss.Cyan)
	isearchCurrentStyle = lipgloss.NewStyle().Bold(true).Background(lipgloss.Color("208"))
	isearchPromptStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan)
	isearchFailingStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Red)

	helpDescriptionStyle = lipgloss.NewStyle().
				Foreground(lipgloss.BrightWhite)

	modalStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(accent).
			Padding(1).
			Width(60)

	closeButtonStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Red).
				Background(buttonBackground)

	commentNavButtonStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Cyan).
				Background(buttonBackground).
				Bold(true)

	modalTitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(accent).
			MarginBottom(1)

	lineNumStyle = lipgloss.NewStyle().
			Foreground(subtle).
			Width(5).
			Align(lipgloss.Right)
	endOfFileStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#858585"))

	cursorLineNumStyle = lipgloss.NewStyle().
				Foreground(warning).
				Bold(true).
				Width(5).
				Align(lipgloss.Right)

	selectedLineNumStyle = lipgloss.NewStyle().
				Foreground(lipgloss.BrightMagenta).
				Bold(true).
				Width(5).
				Align(lipgloss.Right)

	cursorMarker = lipgloss.NewStyle().
			Foreground(warning).
			Bold(true)

	commentAddStyle = lipgloss.NewStyle().Foreground(commentFocusedBorderColor)

	inlineLabelComment = lipgloss.NewStyle().
				Foreground(lipgloss.Blue).
				Bold(true)

	resolvedBadge = lipgloss.NewStyle().
			Foreground(lipgloss.Green).
			Bold(true)

	// Continuation line gutter (for wrapped lines)
	continuationGutter = lipgloss.NewStyle().
				Foreground(subtle).
				Width(gutterWidth - 1).
				Align(lipgloss.Right).
				Render("↪")

	// Markdown syntax highlighting styles
	mdHeadingStyles = newMarkdownHeadingStyles(lipgloss.LightDark(true))

	mdBoldStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightWhite)

	mdItalicStyle = lipgloss.NewStyle().
			Italic(true).
			Foreground(textPrimary)

	mdCodeStyle = lipgloss.NewStyle().
			Foreground(lipgloss.BrightYellow).
			Background(lipgloss.Color("#3a3a3a"))

	mdListMarkerStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Magenta).
				Bold(true)

	formChip = newFormChipPalette(lipgloss.LightDark(true))

	progressColors = newProgressPalette()

	mdCheckboxOpen = lipgloss.NewStyle().
			Foreground(textColors.cyan)

	mdCheckboxDone = lipgloss.NewStyle().
			Foreground(textColors.cyan).
			Bold(true)

	mdCheckboxDoneText = lipgloss.NewStyle().
				Foreground(subtle).
				Strikethrough(true)

	mdBlockquoteBar = lipgloss.NewStyle().
			Foreground(lipgloss.Magenta).
			Bold(true)

	mdBlockquoteStyle = lipgloss.NewStyle().
				Foreground(textPrimary).
				Italic(true)

	mdFenceLanguageStyle  = lipgloss.NewStyle().Foreground(accent)
	mdFenceAttributeStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#71848C"))
	mdHrStyle             = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#646464"))

	disclosureStyle = lipgloss.NewStyle().Foreground(lipgloss.Cyan)

	mdLinkStyle = lipgloss.NewStyle().
			Foreground(lipgloss.BrightCyan).
			Underline(true)

	mdTablePipe = lipgloss.NewStyle().
			Foreground(subtle)

	mdTableSepStyle = lipgloss.NewStyle().
			Foreground(subtle)

	mdTableHeaderStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Magenta).
				Bold(true)

	mdTableCellStyle = lipgloss.NewStyle().
				Foreground(muted)

	// Modal button styles
	modalBtnLabel = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightWhite)

	modalBtnNormal = lipgloss.NewStyle().
			Background(buttonBackground).
			Padding(0, 1)

	modalBtnFocusedLabel = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Black).
				Background(lipgloss.White).
				PaddingLeft(1)

	modalBtnNormalLabel = modalBtnLabel.
				Background(buttonBackground).
				PaddingLeft(1)

	modalBtnFocusedKey = lipgloss.NewStyle().
				Background(lipgloss.BrightYellow).
				Foreground(lipgloss.Black).
				Bold(true)

	modalBtnNormalKey = lipgloss.NewStyle().
				Background(lipgloss.Yellow).
				Foreground(lipgloss.Black).
				Bold(true)

	modalBtnPrimaryLabel, modalBtnPrimaryFocusedLabel = newModalPrimaryStyles(lipgloss.LightDark(true))
	modalDangerBtnLabel, modalDangerBtnFocused        = newModalDangerStyles(lipgloss.LightDark(true))

	// Tab bars use quiet filled labels with Powerline edges.
	inactiveTabStyle = lipgloss.NewStyle().
				Foreground(muted).
				Background(lipgloss.Color("#222222")).
				Padding(0, 1)

	activeTabStyle = lipgloss.NewStyle().
			Foreground(lipgloss.BrightWhite).
			Background(lipgloss.Color("#444444")).
			Padding(0, 1)

	markdownActiveTabStyle = activeTabStyle.
				Foreground(lipgloss.Color("#14372D")).
				Background(lipgloss.Color("#62CAA2"))
	markdownInactiveTabStyle = inactiveTabStyle.Foreground(lipgloss.Color("#96CBB6"))

	fileMatchStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(warning)

	// Diff gutter markers
	diffAddedGutter = lipgloss.NewStyle().
			Foreground(lipgloss.Green).
			Bold(true)

	diffDeletedGutter = lipgloss.NewStyle().
				Foreground(lipgloss.Red).
				Bold(true)

	diffDeletedLineNum = lipgloss.NewStyle().
				Foreground(lipgloss.Red).
				Width(5).
				Align(lipgloss.Right)

	// Change count in tab labels
	tabAddedCount = lipgloss.NewStyle().
			Foreground(lipgloss.Green)
	tabDeletedCount = lipgloss.NewStyle().
			Foreground(lipgloss.Red)
	tabCountDelimiter = lipgloss.NewStyle().
				Foreground(muted)
	measurementAccentStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#9990B4"))
	unitColors = newUnitColors(lipgloss.LightDark(true))

	// Context box in comment/edit modals
	contextBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(subtle).
			Foreground(lipgloss.BrightWhite)

	// Background-dependent styles — initialized with dark defaults,
	// updated at runtime via tea.BackgroundColorMsg.
	selectedLineBg  = lipgloss.NewStyle().Background(lipgloss.Color("#433721"))
	textSelectionBg = lipgloss.NewStyle().Background(lipgloss.Color("#608786"))

	sidebarHighlightBg = lipgloss.NewStyle().
				Reverse(true)

	diffChangedLineBg                            = lipgloss.NewStyle()
	diffDeletedLineBg                            = lipgloss.NewStyle()
	diffCommonTextBg                             = lipgloss.NewStyle()
	diffAddedTextBg                              = lipgloss.NewStyle()
	diffDeletedTextBg                            = lipgloss.NewStyle()
	diffFocusedAddedText, diffFocusedDeletedText color.Color
	// rankMovedUp and rankMovedDown tint the line numbers of ranked items
	// displayed above or below their source position, in yellow and blue
	// rather than the diff colors so a lower rank does not read as removal.
	rankMovedUp   = lipgloss.NewStyle()
	rankMovedDown = lipgloss.NewStyle()
)

func initAdaptiveStylesWithBackground(hasDarkBG bool, background color.Color) {
	ld := lipgloss.LightDark(hasDarkBG)
	terminalIsDark = hasDarkBG
	terminalBackground = background
	markdownPaletteRevision++
	textPrimary = ld(lipgloss.Black, lipgloss.BrightWhite)
	textSecondary = ld(lipgloss.BrightBlack, muted)
	textColors = newTextPalette(ld)
	unreadDotStyle = unreadDotStyle.Foreground(ld(lipgloss.Color("#9A7300"), lipgloss.Color("#AA8000")))
	footerNoticeStyle = footerNoticeStyle.Foreground(ld(lipgloss.Color("#456766"), lipgloss.Color("#608786")))
	footerErrorStyle = footerErrorStyle.Foreground(ld(lipgloss.Color("#805600"), lipgloss.Color("#FFD166")))
	footerActionStyle = footerActionStyle.
		Foreground(ld(lipgloss.Color("#263648"), lipgloss.Color("#CFD8E3"))).
		Background(ld(lipgloss.Color("#E1E8F0"), lipgloss.Color("#26313E")))
	footerActionDivider = ld(lipgloss.Color("#617589"), lipgloss.Color("#7D8A9A"))
	success = textColors.green
	warning = textColors.yellow
	mdCheckboxOpen = mdCheckboxOpen.Foreground(textColors.cyan)
	mdCheckboxDone = mdCheckboxDone.Foreground(textColors.cyan)
	fileMatchStyle = fileMatchStyle.Foreground(warning)
	activeAttachmentColor = ld(textColors.brightYellow, lipgloss.Yellow)
	mdHrStyle = mdHrStyle.Foreground(ld(lipgloss.Color("#9A9A9A"), lipgloss.Color("#646464")))
	endOfFileStyle = endOfFileStyle.Foreground(ld(lipgloss.Color("#8A8A8A"), lipgloss.Color("#858585")))
	mdFenceAttributeStyle = mdFenceAttributeStyle.Foreground(ld(lipgloss.Color("#6B7C85"), lipgloss.Color("#71848C")))
	mdHeadingStyles = newMarkdownHeadingStyles(ld)
	mdLinkStyle = mdLinkStyle.Foreground(textColors.brightCyan)
	helpHeadingStyle = helpHeadingStyle.Foreground(textColors.brightYellow)
	helpKeyStyle = helpKeyStyle.
		Foreground(ld(lipgloss.Color("#126168"), lipgloss.Color("#9AC4CA"))).
		Background(ld(lipgloss.Color("#EFEFEF"), lipgloss.Color("#2C2C2C")))
	isearchPromptStyle = isearchPromptStyle.Foreground(textColors.cyan)
	resolvedBadge = resolvedBadge.Foreground(textColors.green)
	diffAddedGutter = diffAddedGutter.Foreground(textColors.green)
	diffDeletedGutter = diffDeletedGutter.Foreground(textColors.red)
	diffDeletedLineNum = diffDeletedLineNum.Foreground(textColors.red)
	tabAddedCount = tabAddedCount.Foreground(textColors.green)
	tabDeletedCount = tabDeletedCount.Foreground(textColors.red)
	measurementAccentStyle = measurementAccentStyle.Foreground(ld(lipgloss.Color("#685D89"), lipgloss.Color("#9990B4")))
	unitColors = newUnitColors(ld)
	buttonBackground = ld(lipgloss.Color("#E8E8E8"), lipgloss.Color("#3a3a3a"))
	closeButtonStyle = closeButtonStyle.Background(buttonBackground)
	commentNavButtonStyle = commentNavButtonStyle.Foreground(textColors.cyan).Background(buttonBackground)
	modalBtnNormal = modalBtnNormal.Background(buttonBackground)
	commentStyle = commentStyle.Foreground(textSecondary)
	footerDescStyle = footerDescStyle.Foreground(textSecondary)
	lineEditorPlaceholderStyle = lineEditorPlaceholderStyle.Foreground(textSecondary)
	helpDescriptionStyle = helpDescriptionStyle.Foreground(textPrimary)
	helpLegendStyle = helpLegendStyle.Foreground(ld(lipgloss.Blue, lipgloss.BrightBlue))
	mdBoldStyle = mdBoldStyle.Foreground(textPrimary)
	mdItalicStyle = mdItalicStyle.Foreground(textPrimary)
	mdBlockquoteStyle = mdBlockquoteStyle.Foreground(textPrimary)
	mdTableCellStyle = mdTableCellStyle.Foreground(textSecondary)
	modalBtnLabel = modalBtnLabel.Foreground(textPrimary)
	modalBtnNormalLabel = modalBtnLabel.PaddingLeft(1).Background(buttonBackground)
	inactiveTabStyle = inactiveTabStyle.Foreground(textSecondary).Background(ld(lipgloss.Color("#F3F3F3"), lipgloss.Color("#222222")))
	activeTabStyle = activeTabStyle.Foreground(textPrimary).Background(ld(lipgloss.Color("#DADADA"), lipgloss.Color("#444444")))
	markdownActiveTabStyle = activeTabStyle.
		Foreground(ld(lipgloss.Color("#E4FFF0"), lipgloss.Color("#14372D"))).
		Background(ld(lipgloss.Color("#237D58"), lipgloss.Color("#62CAA2")))
	markdownInactiveTabStyle = inactiveTabStyle.Foreground(ld(lipgloss.Color("#386F57"), lipgloss.Color("#96CBB6")))
	tabCountDelimiter = tabCountDelimiter.Foreground(textSecondary)
	contextBoxStyle = contextBoxStyle.Foreground(textPrimary)
	cursorColor := ld(textColors.brightYellow, warning)
	cursorLineNumStyle = cursorLineNumStyle.Foreground(textPrimary)
	selectedLineNumStyle = selectedLineNumStyle.Foreground(textPrimary)
	cursorMarker = cursorMarker.Foreground(cursorColor)
	// Black on yellow looks smudged on a light background; use white keys
	// on dark yellow there instead.
	keyForeground := ld(lipgloss.Color("#FFFFFF"), lipgloss.Black)
	modalBtnNormalKey = modalBtnNormalKey.
		Foreground(keyForeground).
		Background(ld(lipgloss.Color("#A38A00"), lipgloss.Yellow))
	modalBtnFocusedKey = modalBtnFocusedKey.
		Foreground(keyForeground).
		Background(ld(lipgloss.Color("#C0A300"), lipgloss.BrightYellow))
	// Light themes often render ANSI bright black nearly as dark as text.
	gutterColor := ld(lipgloss.Color("#A0A0A0"), subtle)
	lineNumStyle = lineNumStyle.Foreground(gutterColor)
	continuationGutter = lipgloss.NewStyle().
		Foreground(gutterColor).
		Width(gutterWidth - 1).
		Align(lipgloss.Right).
		Render("↪")
	modalBtnFocusedLabel = lipgloss.NewStyle().
		Bold(true).
		Foreground(ld(lipgloss.BrightWhite, lipgloss.Black)).
		Background(ld(lipgloss.Color("#505050"), lipgloss.White)).
		PaddingLeft(1)
	modalBtnPrimaryLabel, modalBtnPrimaryFocusedLabel = newModalPrimaryStyles(ld)
	modalDangerBtnLabel, modalDangerBtnFocused = newModalDangerStyles(ld)

	selectedLineBg = selectedLineBg.Background(ld(lipgloss.Color("#F5E8CB"), lipgloss.Color("#433721")))
	textSelectionBg = lipgloss.NewStyle().
		Background(ld(lipgloss.Color("#CADEDD"), lipgloss.Color("#608786")))

	sidebarHighlightBg = lipgloss.NewStyle().
		Background(ld(lipgloss.Color("#D8E8F8"), lipgloss.Color("#1E3A5F"))).
		Foreground(ld(lipgloss.Color("#333333"), lipgloss.Color("#E0E0E0")))
	threadHeaderStyle = threadHeaderStyle.Background(ld(lipgloss.Color("#F1F3F6"), lipgloss.Color("#22252A")))

	mdCodeStyle = lipgloss.NewStyle().
		Foreground(textColors.brightYellow).
		Background(ld(lipgloss.Color("#E0E0E0"), lipgloss.Color("#3a3a3a")))

	formChip = newFormChipPalette(ld)
	progressColors = newProgressPalette()

	// Match the Codex line fills on white and near-black backgrounds.
	// Blend against the actual background for other terminal palettes.
	lightAdded, lightDeleted := lipgloss.Color("#B5F7C3"), lipgloss.Color("#FFD7D3")
	darkAdded, darkDeleted := lipgloss.Color("#507055"), lipgloss.Color("#84483B")
	diffChangedLineBg = lipgloss.NewStyle().
		Background(tintedBackground(ld(lightAdded, darkAdded), 50))

	diffDeletedLineBg = lipgloss.NewStyle().
		Background(tintedBackground(ld(lightDeleted, darkDeleted), 50))

	diffCommonTextBg = lipgloss.NewStyle().
		Background(tintedBackground(ld(lipgloss.Color("#E8E8E8"), lipgloss.Color("#303030")), 35))

	diffAddedTextBg = lipgloss.NewStyle().
		Background(ld(tintedBackground(lipgloss.Color("#A8DDA8"), 50), tintedBackground(darkAdded, 65)))

	diffDeletedTextBg = lipgloss.NewStyle().
		Background(ld(tintedBackground(lipgloss.Color("#E8A8A8"), 50), tintedBackground(darkDeleted, 65)))

	diffFocusedAddedText = ld(lipgloss.Color("#BFFAC8"), lipgloss.Color("#00431D"))
	diffFocusedDeletedText = ld(lipgloss.Color("#FFE3E1"), lipgloss.Color("#681A16"))

	rankMovedUp = lipgloss.NewStyle().Background(ld(lipgloss.Color("#EEDC9A"), lipgloss.Color("#5E5220")))
	rankMovedDown = lipgloss.NewStyle().Background(ld(lipgloss.Color("#B8CCF0"), lipgloss.Color("#2A3F6E")))
}

// formChipPalette styles form labels, which sit on a gray chip after a
// colored badge.  On light backgrounds, colored text on the chip uses darker
// shades than the ANSI colors to keep its contrast.
type formChipPalette struct {
	label, code, link lipgloss.Style
	cyan, green, red  color.Color
	// requiredBadge is the background of unanswered required badges, where
	// ANSI red looks muddy on light backgrounds.
	requiredBadge                                                       color.Color
	badgeSymbol                                                         color.Color
	rankBackground, fixedRankBackground, rankHandleForeground           color.Color
	rankDragForeground                                                  color.Color
	rankPendingBadge, rankSavedBadge, rankRequiredBadge, fixedRankBadge color.Color
	rankBadgeSymbol                                                     color.Color
}

func (m AppModel) renderTag(text string, style lipgloss.Style, ink color.Color) string {
	fill := style.GetForeground()
	edge := style.Bold(false).Underline(false)
	style = style.Foreground(ink).Background(fill)
	if style.GetUnderline() {
		style = style.UnderlineColor(ink)
	}
	return edge.Render(m.icons.Edge(icons.PillLeft)) +
		style.Render(text) +
		edge.Render(m.icons.Edge(icons.PillRight))
}

func headerPercentStyle() lipgloss.Style {
	ld := lipgloss.LightDark(terminalIsDark)
	return lipgloss.NewStyle().
		Foreground(ld(lipgloss.Color("#405800"), lipgloss.Color("#C3DE59"))).
		Background(ld(lipgloss.Color("#D7D9D0"), lipgloss.Color("#555555"))).
		Bold(true)
}

func inlineCommentHeaderBackground() color.Color {
	return lipgloss.LightDark(terminalIsDark)(lipgloss.Color("#DEE8F5"), lipgloss.Color("#282F38"))
}

func newFormChipPalette(ld lipgloss.LightDarkFunc) formChipPalette {
	return formChipPalette{
		label: lipgloss.NewStyle().
			Foreground(ld(lipgloss.Black, lipgloss.BrightWhite)).
			Background(ld(lipgloss.Color("#D9D9D9"), lipgloss.Color("#3a3a3a"))),
		code: lipgloss.NewStyle().
			Foreground(ld(lipgloss.Color("#6B5200"), lipgloss.BrightYellow)).
			Background(ld(lipgloss.Color("#C4C4C4"), lipgloss.Color("#3a3a3a"))),
		link: lipgloss.NewStyle().
			Foreground(ld(lipgloss.Color("#005A80"), lipgloss.BrightCyan)).
			Underline(true),
		cyan:  ld(lipgloss.Color("#00646E"), lipgloss.Cyan),
		green: ld(lipgloss.Color("#22652A"), lipgloss.Green),
		red:   textColors.red,

		requiredBadge:        ld(lipgloss.Color("#E09494"), lipgloss.Red),
		badgeSymbol:          ld(lipgloss.Color("#FFFFFF"), lipgloss.Black),
		rankBackground:       ld(lipgloss.Color("#E5EFEB"), lipgloss.Color("#23332E")),
		fixedRankBackground:  ld(lipgloss.Color("#EAE4D7"), lipgloss.Color("#3D392E")),
		rankHandleForeground: ld(lipgloss.Color("#6E6E6E"), lipgloss.Color("#8F8F8F")),
		rankDragForeground:   ld(lipgloss.Color("#4D4D4D"), lipgloss.Color("#C6C6C6")),
		rankPendingBadge:     ld(lipgloss.Color("#39BDD7"), lipgloss.Color("#7EC0C4")),
		rankSavedBadge:       ld(lipgloss.Color("#65C675"), lipgloss.Color("#A4C477")),
		rankRequiredBadge:    ld(lipgloss.Color("#F77887"), lipgloss.Color("#E9989D")),
		fixedRankBadge:       ld(lipgloss.Color("#E7AF4B"), lipgloss.Color("#CFBC8F")),
		rankBadgeSymbol:      ld(lipgloss.Color("#111820"), lipgloss.Black),
	}
}

func newUnitColors(ld lipgloss.LightDarkFunc) map[string]color.Color {
	// Each step changes hue and increases contrast against the background.
	shades := [...]color.Color{
		ld(lipgloss.Color("#247577"), lipgloss.Color("#5F9CA4")), // nano and smaller
		ld(lipgloss.Color("#146ABC"), lipgloss.Color("#6F98DA")), // micro
		ld(lipgloss.Color("#4E61A5"), lipgloss.Color("#9496EF")), // milli
		ld(lipgloss.Color("#704D9A"), lipgloss.Color("#B595F4")), // base
		ld(lipgloss.Color("#843E80"), lipgloss.Color("#D88DE0")), // kilo
		ld(lipgloss.Color("#94305D"), lipgloss.Color("#F194B5")), // mega
		ld(lipgloss.Color("#95263B"), lipgloss.Color("#FFA496")), // giga
		ld(lipgloss.Color("#852A18"), lipgloss.Color("#FFBF60")), // tera
		ld(lipgloss.Color("#6E3207"), lipgloss.Color("#FFCE78")), // peta
		ld(lipgloss.Color("#42362D"), lipgloss.Color("#FFDCAD")), // exa
		ld(lipgloss.Color("#402A00"), lipgloss.Color("#FFEDC8")), // zetta
		ld(lipgloss.Color("#231909"), lipgloss.Color("#FFFDF4")), // yotta
	}
	colors := make(map[string]color.Color)
	for symbol, unit := range tableUnits {
		colors[symbol] = shades[unit.shade+3]
	}
	return colors
}

func formGroupColors(count int, ld lipgloss.LightDarkFunc) []color.Color {
	colors := []color.Color{
		ld(lipgloss.Color("#CC6072"), lipgloss.Color("#AC4758")),
		ld(lipgloss.Color("#B97348"), lipgloss.Color("#9B5326")),
		ld(lipgloss.Color("#998030"), lipgloss.Color("#7D680E")),
		ld(lipgloss.Color("#598A56"), lipgloss.Color("#39713C")),
		ld(lipgloss.Color("#418785"), lipgloss.Color("#237274")),
		ld(lipgloss.Color("#5E83BB"), lipgloss.Color("#3E639B")),
		ld(lipgloss.Color("#966AAE"), lipgloss.Color("#79538D")),
	}
	if count <= len(colors) {
		return colors[:count]
	}
	// Keep the main hues and add shades between them for larger forms.
	gaps := len(colors) - 1
	extra := count - len(colors)
	for i := range gaps {
		between := extra / gaps
		if i < extra%gaps {
			between++
		}
		if between > 0 {
			shades := lipgloss.Blend1D(between+2, colors[i], colors[i+1])
			colors = append(colors, shades[1:len(shades)-1]...)
		}
	}
	return colors
}

// Primary role colors remain visible independently of keyboard focus.
func newModalPrimaryStyles(ld lipgloss.LightDarkFunc) (lipgloss.Style, lipgloss.Style) {
	return modalBtnNormalLabel.Foreground(ld(lipgloss.Color("#2456A6"), lipgloss.Color("#78ADFF"))).Bold(true),
		modalBtnFocusedLabel.Foreground(ld(lipgloss.Color("#F3F7FF"), lipgloss.Color("#12325F"))).Background(ld(lipgloss.Color("#285BA5"), lipgloss.Color("#90B8F0"))).Bold(true).Underline(true)
}

func newModalDangerStyles(ld lipgloss.LightDarkFunc) (lipgloss.Style, lipgloss.Style) {
	return lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#B42318"), lipgloss.Color("#FF9B91"))).Background(buttonBackground).Bold(true).PaddingLeft(1),
		lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#FFF3F1"), lipgloss.Color("#7B1E1A"))).Background(ld(lipgloss.Color("#A63D36"), lipgloss.Color("#FCE2DE"))).Bold(true).Underline(true).PaddingLeft(1)
}

// textPalette holds foregrounds for text on the terminal background.  On
// dark backgrounds they are the ANSI colors, whose bright variants stand
// out.  On light backgrounds, where ANSI colors are too pale to read, they
// are fixed shades, and the bright variants are darker so they stand out
// there in the same way.
func newMarkdownHeadingStyles(ld lipgloss.LightDarkFunc) [6]lipgloss.Style {
	colors := [...]struct{ light, dark string }{
		{"#803B80", "#F4A7EA"},
		{"#903F70", "#E39ADB"},
		{"#146477", "#7CD9F0"},
		{"#136F70", "#79D2CD"},
		{"#396658", "#93C8A9"},
		{"#495A62", "#A6B6C5"},
	}
	var styles [len(colors)]lipgloss.Style
	for i, c := range colors {
		styles[i] = lipgloss.NewStyle().Foreground(ld(lipgloss.Color(c.light), lipgloss.Color(c.dark))).Bold(i < 4)
	}
	return styles
}

type textPalette struct {
	red, green, yellow, cyan color.Color
	brightYellow, brightCyan color.Color
}

func newTextPalette(ld lipgloss.LightDarkFunc) textPalette {
	return textPalette{
		red:          ld(lipgloss.Color("#E8604A"), lipgloss.Red),
		green:        ld(lipgloss.Color("#4CAF50"), lipgloss.Green),
		yellow:       ld(lipgloss.Color("#E0A100"), lipgloss.Yellow),
		cyan:         ld(lipgloss.Color("#1A9BAE"), lipgloss.Cyan),
		brightYellow: ld(lipgloss.Color("#D29600"), lipgloss.BrightYellow),
		brightCyan:   ld(lipgloss.Color("#00768A"), lipgloss.BrightCyan),
	}
}

// progressPalette colors item counts and tab markers by completion state.
// On light backgrounds, ANSI colors are too pale on the gray summary chip.
type progressPalette struct {
	required, pending, complete color.Color
}

func newProgressPalette() progressPalette {
	return progressPalette{
		required: textColors.red,
		pending:  textColors.cyan,
		complete: success,
	}
}

// bgToAnsi converts a lipgloss color to a raw ANSI background escape
// sequence.  Palette colors keep their index so the terminal theme applies,
// and other colors become truecolor.  Returns "" if the color is nil or
// zero-alpha.
func bgToAnsi(c color.Color) string {
	return colorToAnsi(c, 40)
}

func fgToAnsi(c color.Color) string {
	return colorToAnsi(c, 30)
}

func tintedBackground(foreground color.Color, tint uint32) color.Color {
	red, green, blue, _ := foreground.RGBA()
	backgroundRed, backgroundGreen, backgroundBlue, _ := terminalBackground.RGBA()
	return color.RGBA{
		R: uint8((backgroundRed*(100-tint) + red*tint) / 100 >> 8),
		G: uint8((backgroundGreen*(100-tint) + green*tint) / 100 >> 8),
		B: uint8((backgroundBlue*(100-tint) + blue*tint) / 100 >> 8),
		A: 255,
	}
}

// colorToAnsi returns the SGR sequence for c, with base 30 for the
// foreground or 40 for the background.
func colorToAnsi(c color.Color, base int) string {
	switch c := c.(type) {
	case nil:
		return ""
	case ansi.BasicColor:
		if c < 8 {
			return fmt.Sprintf("\033[%dm", base+int(c))
		}
		return fmt.Sprintf("\033[%dm", base+52+int(c))
	case ansi.IndexedColor:
		return fmt.Sprintf("\033[%d;5;%dm", base+8, int(c))
	}
	r, g, b, a := c.RGBA()
	if a == 0 {
		return ""
	}
	// RGBA() returns 16-bit values; scale to 8-bit.
	return fmt.Sprintf("\033[%d;2;%d;%d;%dm", base+8, r>>8, g>>8, b>>8)
}

func disclosureGlyph(collapsed bool) string {
	if collapsed {
		return "▸ "
	}
	return "▾ "
}

func trailingDisclosureGlyph(symbols icons.Set, collapsed bool) string {
	if collapsed {
		return " " + symbols.Glyph(icons.AngleRight, "›")
	}
	return " " + symbols.Glyph(icons.AngleDown, "⌄")
}

func (m AppModel) applyBackgroundColor(msg tea.BackgroundColorMsg) (tea.Model, tea.Cmd) {
	recolor := msg.IsDark() != terminalIsDark
	var clearMath imageDeletions
	initAdaptiveStylesWithBackground(msg.IsDark(), msg.Color)
	m.layoutStory()
	if recolor {
		for key, side := range m.commentImages {
			if key.renderBody == "" {
				continue
			}
			clearMath.drop(side)
			*side = previewSide{}
		}
	}
	for i := range m.tabs {
		if recolor {
			if tab := &m.tabs[i]; mermaidFilePath(tab.path) {
				for _, before := range tab.previewSides() {
					side := tab.preview.side(before)
					clearMath.drop(side)
					*side = previewSide{}
				}
			}
			for j := range m.tabs[i].markdownImages {
				ref := &m.tabs[i].markdownImages[j]
				if ref.renderBody == "" {
					continue
				}
				clearMath.drop(&ref.previewSide)
				ref.previewSide = previewSide{}
			}
		}
		if recolor && m.tabs[i].chromaLines != nil {
			m.tabs[i].resetHighlightCache()
			m.tabs[i].ensureHighlightCache()
		}
	}
	m.modalTextarea.SetStyles(modalTextareaStyles(msg.IsDark()))
	if recolor && m.editorImages.active {
		m.applyEditorImages(m.editorImages.value)
	}
	if len(m.tabs) > 0 && m.tab().state != nil {
		m.rebuildContent()
		m.updateCommentSidebar()
	}
	return m, m.images.delete(&clearMath)
}
