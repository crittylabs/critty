package tui

import (
	"cmp"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v3/internal/icons"
)

type tableSort struct {
	column     int
	descending bool
	order      []int // zero-based source indices, excluding the header and separator
}

type tableSortKey struct {
	folder bool
	tableMagnitude
	parts []tablePart
}

type tableMagnitude struct {
	unit   string
	number *big.Rat
}

type tablePart struct {
	prefix string
	tableMagnitude
}

const tableNumber = `(?:(?:[0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)(?:\.[0-9]+)?|\.[0-9]+)`

var tableQuantity = regexp.MustCompile(`^([+-]?` + tableNumber + `)[ \t]*([\pL%°µ][^\s]*)?([ \t]+.*)?$`)
var tableDatePrefix = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}(?:T|$)`)

// Require a word boundary before a number so identifiers like AAA20 stay intact.
var embeddedQuantity = regexp.MustCompile(`(?:^|[^\pL\pN\pM_])([+-]?` + tableNumber + `)(?:[ \t]*([\pL%°]+))?`)

type tableUnit struct {
	base  string
	scale *big.Rat
	shade int
}

// Only split prefixes on known unit symbols.  In particular, m by itself
// means meters, while ms means milliseconds.
var tableUnits = func() map[string]tableUnit {
	units := make(map[string]tableUnit)
	for unit, power := range byteUnitPowers {
		base := int64(1000)
		if strings.HasSuffix(unit, "iB") {
			base = 1024
		}
		factor := new(big.Int).Exp(big.NewInt(base), big.NewInt(int64(power)), nil)
		units[unit] = tableUnit{"B", new(big.Rat).SetInt(factor), power}
	}
	for prefix, exponent := range map[string]int{
		"p": -12, "n": -9, "µ": -6, "μ": -6, "u": -6, "m": -3, "c": -2, "d": -1, "": 0,
		"da": 1, "h": 2, "k": 3, "M": 6, "G": 9, "T": 12, "P": 15, "E": 18, "Z": 21, "Y": 24,
	} {
		scale, _ := new(big.Rat).SetString("1e" + strconv.Itoa(exponent))
		for _, symbol := range strings.Fields("s m g L A K mol cd Hz N Pa J W C V F Ω S Wb T H lm lx Bq Gy Sv kat bit bps") {
			units[prefix+symbol] = tableUnit{symbol, scale, max(-3, exponent/3)}
		}
		units[prefix+"l"] = units[prefix+"L"]
	}
	return units
}()

func newTableSortKey(text string) tableSortKey {
	text = strings.TrimSpace(text)
	var key tableSortKey
	// Compare directory labels by name, independent of the file type icon.
	if icon, name, ok := strings.Cut(text, " "); ok {
		switch icon {
		case "📁", "📂", "▸", "▾", strings.TrimSpace(icons.Nerd.Glyph(icons.FolderClosed, "")), strings.TrimSpace(icons.Nerd.Glyph(icons.FolderOpen, "")):
			key.folder = true
			text = strings.TrimSpace(name)
		default:
			r, n := utf8.DecodeRuneInString(icon)
			if icon == "▪" || n == len(icon) && unicode.Is(unicode.Co, r) {
				text = strings.TrimSpace(name)
			}
		}
	}
	if match := tableQuantity.FindStringSubmatch(text); match != nil {
		key.tableMagnitude = newTableMagnitude(match[1], match[2])
		return key
	}
	key.parts = tableTextParts(text)
	return key
}

func tableTextParts(text string) []tablePart {
	// Keep ISO dates in lexical order, including their time zone suffixes.
	if tableDatePrefix.MatchString(text) {
		return []tablePart{{prefix: text}}
	}
	var parts []tablePart
	offset := 0
	for _, loc := range embeddedQuantity.FindAllStringSubmatchIndex(text, -1) {
		start, end := loc[2], loc[3]
		symbol := ""
		if loc[4] >= 0 {
			symbol = text[loc[4]:loc[5]]
		}
		number := text[start:end]
		if _, known := tableUnits[symbol]; known {
			end = loc[5]
		} else {
			symbol = ""
		}
		parts = append(parts, tablePart{text[offset:start], newTableMagnitude(number, symbol)})
		offset = end
	}
	return append(parts, tablePart{prefix: text[offset:]})
}

func newTableMagnitude(value, symbol string) tableMagnitude {
	number, _ := new(big.Rat).SetString(strings.ReplaceAll(value, ",", ""))
	if unit, ok := tableUnits[symbol]; ok {
		return tableMagnitude{unit.base, number.Mul(number, unit.scale)}
	}
	return tableMagnitude{symbol, number}
}

func (a tableMagnitude) compare(b tableMagnitude) int {
	if c := cmp.Compare(a.unit, b.unit); c != 0 {
		return c
	}
	return a.number.Cmp(b.number)
}

// Group unlike units before comparing magnitudes.  Falling back to text
// pair by pair would make the ordering of mixed columns non-transitive.
func (a tableSortKey) compare(b tableSortKey) int {
	if a.folder != b.folder {
		if a.folder {
			return -1
		}
		return 1
	}
	if a.number != nil && b.number != nil {
		return a.tableMagnitude.compare(b.tableMagnitude)
	}
	if a.number != nil {
		return -1
	}
	if b.number != nil {
		return 1
	}
	return slices.CompareFunc(a.parts, b.parts, func(x, y tablePart) int {
		if c := cmp.Compare(x.prefix, y.prefix); c != 0 {
			return c
		}
		if x.number == nil || y.number == nil {
			return 0
		}
		return x.compare(y.tableMagnitude)
	})
}

func (t *FileTab) sortedTableRows(first, end, column int, descending bool) []int {
	order := make([]int, end-first)
	keys := make([]tableSortKey, len(order))
	for i := range order {
		order[i] = first + i
		cells := t.markdownTableCells(first+i+1, nil, nil)
		if column < len(cells) {
			keys[i] = newTableSortKey(ansi.Strip(cells[column]))
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if descending {
			a, b = b, a
		}
		return keys[a-first].compare(keys[b-first])
	})
	return order
}

func (m *AppModel) cycleTableSort(block *horizontalBlockViewport, column int) {
	t := m.tab()
	cache := t.markdown
	start := block.startLine
	previous, active := cache.tableSorts[start]
	if active && previous.column == column && previous.descending {
		delete(cache.tableSorts, start)
	} else {
		state := tableSort{column: column, descending: active && previous.column == column}
		state.order = t.sortedTableRows(start+1, block.endLine, column, state.descending)
		if cache.tableSorts == nil {
			cache.tableSorts = make(map[int]tableSort)
		}
		cache.tableSorts[start] = state
	}
	if m.textSelection.active {
		m.clearTextSelection()
	}
	m.focused = contentPane
	t.cursorLine, t.cursorSide = start, ""
	t.cursorOnAnnotation, t.cursorOnForm = false, false
	if !m.embedded {
		m.updateCommentSidebar()
	}
	m.rebuildContent()
}

func (m *AppModel) sortTableAt(x, y int) bool {
	target, ok := m.contentMouseTargetAt(x, y)
	if !ok || target.annotation || target.side != "" || m.tab().selecting {
		return false
	}
	block := m.horizontalBlockAtLine(target.line)
	if !block.sortableTable() || target.line != block.startLine || x < block.left || x >= block.left+block.window.width {
		return false
	}
	pos := x - block.left + block.window.offset
	for i, width := range block.tableWidths {
		if pos > 0 && pos <= width+2 {
			m.cycleTableSort(block, i)
			return true
		}
		pos -= width + 3
	}
	return false
}

func (m *AppModel) currentSortableTable() *horizontalBlockViewport {
	if m.focused != contentPane || len(m.tabs) == 0 {
		return nil
	}
	t := m.tab()
	if t.cursorSide != "" || t.cursorOnAnnotation || t.selecting {
		return nil
	}
	block := m.horizontalBlockAtLine(t.cursorLine)
	if !block.sortableTable() {
		return nil
	}
	return block
}

// toggleTableRules shows or hides the lines between the rows of the table at
// the cursor.  Each table keeps its own setting.
func (m *AppModel) toggleTableRules() bool {
	block := m.currentSortableTable()
	if block == nil {
		return false
	}
	t := m.tab()
	key := t.tableWidthKey(block.startLine)
	if t.tableRowRules[key] {
		delete(t.tableRowRules, key)
	} else {
		if t.tableRowRules == nil {
			t.tableRowRules = make(map[tableWidthKey]bool)
		}
		t.tableRowRules[key] = true
	}
	if m.textSelection.active {
		m.clearTextSelection()
	}
	// The lines above the cursor shift its row, so scroll by the same
	// amount to keep the row where the user is looking.
	before, anchored := m.contentRenderedRange(t.cursorSide, t.cursorLine, t.cursorLine)
	screenRow := before.start - m.contentViewport.YOffset()
	m.rebuildContent()
	if after, ok := m.contentRenderedRange(t.cursorSide, t.cursorLine, t.cursorLine); anchored && ok {
		m.contentViewport.SetYOffset(max(0, after.start-screenRow))
	}
	return true
}

func (block *horizontalBlockViewport) sortableTable() bool {
	return block != nil && len(block.tableWidths) > 0 && block.endLine > block.startLine+1
}

func (m *AppModel) sortTableKey(next bool) bool {
	block := m.currentSortableTable()
	if block == nil {
		return false
	}
	t := m.tab()
	state, active := t.markdown.tableSorts[block.startLine]
	column := state.column
	if next && active {
		column = (column + 1) % len(block.tableWidths)
	}
	left := 0
	for _, w := range block.tableWidths[:column] {
		left += w + 3
	}
	right := left + block.tableWidths[column] + 3
	if left < block.window.offset || right > block.window.offset+block.window.width {
		if t.horizontalOffsets == nil {
			t.horizontalOffsets = make(map[int]int)
		}
		t.horizontalOffsets[block.startLine] = block.window.clamp(right - block.window.width)
	}
	m.cycleTableSort(block, column)
	m.scrollToCursor()
	return true
}
