package tui

import (
	"regexp"
	"strings"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"

	"github.com/crittylabs/critty/v2/internal/document"
	"github.com/crittylabs/critty/v2/internal/icons"
)

type codeOutlineCache struct {
	doc           *document.Document
	path, content string
	partial       bool
	rows          []outlineSymbol
}

var outlineRubyHeredoc = regexp.MustCompile("^<<-?[\"'`]?([a-zA-Z_][a-zA-Z0-9_]*)")
var outlineCppRaw = regexp.MustCompile(`(?:u8|u|U|L)?R"([^\s()\\]{0,16})\(`)

func outlineLanguage(lexer chroma.Lexer) string {
	if lexer == nil {
		return ""
	}
	for _, alias := range lexer.Config().Aliases {
		switch alias {
		case "jsx":
			return "javascript"
		case "tsx":
			return "typescript"
		case "javascript", "typescript", "rust", "ruby", "python", "swift", "kotlin", "c", "cpp", "java", "bash", "objective-c", "zig", "perl", "emacs-lisp", "lua", "vim":
			return alias
		}
	}
	return ""
}

func (t *FileTab) ensureCodeOutline() *codeOutlineCache {
	if c := t.codeOutline; c != nil && c.doc == t.doc && c.path == t.path && c.content == t.doc.Content && c.partial == (t.doc.Known != nil) {
		return c
	}
	lexer := t.lexer
	if lexer == nil {
		lexer = t.codeLexer(t.doc.Content)
	}
	language := outlineLanguage(lexer)
	if language == "" {
		return nil
	}
	c := &codeOutlineCache{doc: t.doc, path: t.path, content: t.doc.Content, partial: t.doc.Known != nil}
	if mask := t.outlineMask; mask != nil && mask.language == language && mask.source == t.doc.Content && t.doc.Known == nil {
		c.rows = parseMaskedOutline(language, mask.code, 0)
	} else {
		c.rows = parseOutlineDocument(t.doc, func(source string, offset int) []outlineSymbol {
			return parseCodeOutline(language, source, offset)
		})
	}
	for i := range c.rows {
		c.rows[i].tokenize(lexer, false)
	}
	t.codeOutline = c
	return c
}

// outlineMask collects the masked source during a highlight pass so the
// outline needs no second lexer pass over the same document.
type outlineMask struct {
	language, source, code string
	b                      strings.Builder
}

func newOutlineMask(language, source string) *outlineMask {
	m := &outlineMask{language: language, source: source}
	m.b.Grow(len(source))
	return m
}

func (m *outlineMask) observe(token chroma.Token) {
	maskToken(&m.b, token)
}

func (m *outlineMask) finish() *outlineMask {
	if m.b.Len() != len(m.source) {
		return nil
	}
	m.code = maskRawStrings(m.language, m.source, m.b.String())
	return m
}

// maskToken blanks comment and string data while keeping byte offsets and
// physical lines.
func maskToken(b *strings.Builder, token chroma.Token) {
	if token.Type.InCategory(chroma.Comment) || token.Type.InSubCategory(chroma.LiteralString) {
		for _, c := range []byte(token.Value) {
			if c != '\n' && c != '\r' && c != '\t' {
				c = ' '
			}
			b.WriteByte(c)
		}
	} else {
		b.WriteString(token.Value)
	}
}

// maskRawStrings hides C++ raw string literals, which the lexers leave as code.
func maskRawStrings(language, source, code string) string {
	if language != "cpp" && language != "objective-c" {
		return code
	}
	masked := []byte(code)
	end := 0
	for _, m := range outlineCppRaw.FindAllStringSubmatchIndex(source, -1) {
		if m[0] < end || m[1] > len(masked) || masked[m[0]] == ' ' {
			continue
		}
		terminator := ")" + source[m[2]:m[3]] + "\""
		end = len(masked)
		if i := strings.Index(source[m[1]:], terminator); i >= 0 {
			end = min(end, m[1]+i+len(terminator))
		}
		for j := m[0]; j < end; j++ {
			if masked[j] != '\n' && masked[j] != '\r' {
				masked[j] = ' '
			}
		}
	}
	return string(masked)
}

// Gaps in a supplied diff must not carry lexical or nesting state across runs.
func parseOutlineDocument(doc *document.Document, parse func(string, int) []outlineSymbol) []outlineSymbol {
	if doc.Known == nil {
		return parse(doc.Content, 0)
	}
	var rows []outlineSymbol
	for start := 0; start < len(doc.Lines); {
		if !doc.HasLine(start + 1) {
			start++
			continue
		}
		end := start + 1
		for end < len(doc.Lines) && doc.HasLine(end+1) {
			end++
		}
		rows = append(rows, parse(strings.Join(doc.Lines[start:end], "\n"), start)...)
		start = end
	}
	return rows
}

// Keep byte offsets and physical lines while hiding comments and string data.
// The existing lexers handle common raw strings, docstrings, and heredocs.
func outlineCode(language, source string) string {
	if language == "ruby" {
		// Use the lexer's recognized opener for Ruby's squiggly spelling.
		// This changes neither byte offsets nor the declarations we extract.
		source = strings.ReplaceAll(source, "<<~", "<<-")
	}
	lexer := lexers.Get(language)
	if lexer == nil {
		return ""
	}
	tokens, err := lexer.Tokenise(source, chroma.WithEnsureLF(false))
	if err != nil {
		return ""
	}
	var b strings.Builder
	b.Grow(len(source))
	heredocs := map[int]string{}
	line := 0
	ok := scanTokens(tokens, func(token chroma.Token) bool {
		line += strings.Count(token.Value, "\n")
		if language == "ruby" && token.Type == chroma.LiteralString {
			if m := outlineRubyHeredoc.FindStringSubmatch(token.Value); m != nil {
				heredocs[line] = m[1]
			}
		}
		maskToken(&b, token)
		return true
	})
	if !ok {
		return ""
	}
	code := maskRawStrings(language, source, b.String())
	if len(heredocs) > 0 {
		// Chroma marks Ruby heredoc openers but does not consume their bodies.
		original, masked := strings.Split(source, "\n"), strings.Split(code, "\n")
		end := ""
		for i := range min(len(original), len(masked)) {
			if end == "" {
				end = heredocs[i]
			}
			if end != "" {
				masked[i] = strings.Repeat(" ", len(masked[i]))
				if strings.TrimSpace(original[i]) == end {
					end = ""
				}
			}
		}
		code = strings.Join(masked, "\n")
	}
	return code
}

type codeDeclaration struct {
	label, kind string
	name        string
	symbol      icons.Kind
	start, body int
	generic     bool
	prototype   bool
	prefix      bool
	needsArrow  bool
}

func parseCodeOutline(language, source string, offset int) []outlineSymbol {
	return parseMaskedOutline(language, outlineCode(language, source), offset)
}

// parseMaskedOutline extracts declarations from source whose comments and
// strings were already masked by outlineCode or a highlight pass.
func parseMaskedOutline(language, code string, offset int) []outlineSymbol {
	lines := strings.Split(code, "\n")
	var rows []outlineSymbol
	type scope struct {
		depth  int
		kind   string
		symbol icons.Kind
	}
	var parents []scope
	depth, base := 0, 0
	opens := map[int]scope{}
	indented := language == "python" || language == "ruby" || language == "lua" || language == "vim"
	open, close := byte('{'), byte('}')
	if language == "emacs-lisp" {
		open, close = '(', ')'
	}
	// Semicolon packages and Objective-C containers have no enclosing braces.
	region, regionDepth := 0, 0
	for i, line := range lines {
		text := strings.TrimSpace(line)
		indent := outlineIndent(line)
		if indented && text != "" {
			for len(parents) > 0 && parents[len(parents)-1].depth >= indent {
				parents = parents[:len(parents)-1]
			}
		}
		if language == "objective-c" && strings.HasPrefix(text, "@end") {
			region = 0
		}
		decl, ok := outlineDeclaration(language, text)
		container := language == "objective-c" && outlineObjCType.MatchString(text)
		packageLine := language == "perl" && strings.HasPrefix(text, "package ")
		if language == "objective-c" && outlineObjCMethod.MatchString(text) {
			decl = outlineObjCSelector(lines, i)
			ok = decl.label != ""
		}
		if ok && !indented && !container && language != "emacs-lisp" {
			var arrow bool
			decl.body, decl.prototype, arrow = outlineBody(lines, i, len(line)-len(strings.TrimLeft(line, " \t"))+decl.start, base)
			ok = !decl.needsArrow || arrow
			if decl.generic {
				inFunction := len(parents) > 0 && parents[len(parents)-1].kind == "function"
				ok = !inFunction && (decl.body >= 0 || decl.prototype && (decl.prefix || len(parents) > 0))
			}
		}
		if ok {
			parentRegion := region
			for _, parent := range parents {
				if parent.kind == "package" {
					parentRegion = 0
				}
			}
			level := len(parents) + parentRegion + 1
			if container || packageLine {
				level = len(parents) + 1
			}
			kind := decl.symbol
			if kind == 0 {
				kind = icons.Class
				if decl.kind == "function" {
					kind = icons.Function
				}
			}
			if kind == icons.Function && len(parents) > 0 {
				parent := parents[len(parents)-1]
				if parent.kind == "type" && (parent.symbol == icons.Class || parent.symbol == icons.Struct || parent.symbol == icons.Interface || parent.symbol == icons.Enum) {
					kind = icons.Method
				}
			}
			rows = append(rows, outlineSymbol{outlineHeading: outlineHeading{line: i + 1 + offset, level: level, label: decl.label}, kind: kind, name: decl.name})
			if container && !strings.Contains(text, ";") || packageLine && decl.prototype {
				region, regionDepth = 1, depth
			}
			if language == "emacs-lisp" {
				decl.body = base + len(line) - len(strings.TrimLeft(line, " \t"))
			}
			if packageLine {
				decl.kind = "package"
			}
			if indented {
				parents = append(parents, scope{indent, decl.kind, kind})
			} else if decl.body >= 0 {
				opens[decl.body] = scope{kind: decl.kind, symbol: kind}
			}
		}
		if !indented {
			for j := range len(line) {
				switch line[j] {
				case open:
					depth++
					if parent, ok := opens[base+j]; ok {
						parent.depth = depth
						parents = append(parents, parent)
						delete(opens, base+j)
					}
				case close:
					for len(parents) > 0 && parents[len(parents)-1].depth >= depth {
						parents = parents[:len(parents)-1]
					}
					depth = max(0, depth-1)
					if depth < regionDepth {
						region = 0
					}
				}
			}
		}
		base += len(line) + 1
	}
	return rows
}

func outlineIndent(line string) int {
	indent := 0
	for _, c := range line {
		switch c {
		case ' ':
			indent++
		case '\t':
			indent = (indent/8 + 1) * 8
		default:
			return indent
		}
	}
	return indent
}

// Bounded lookahead handles ordinary multiline signatures and Allman braces.
// Stop before another declaration instead of claiming its body as our own.
func outlineBody(lines []string, first, start, base int) (body int, prototype, arrow bool) {
	parens, brackets, scanned := 0, 0, 0
	for i := first; i < min(len(lines), first+16); i++ {
		line := lines[i]
		if i > first {
			trimmed := strings.TrimSpace(line)
			if parens == 0 && brackets == 0 && (outlineBoundary.MatchString(trimmed) || outlineCall.MatchString(trimmed) && !strings.HasPrefix(trimmed, ":")) {
				return -1, false, arrow
			}
			start = 0
		}
		for j := start; j < len(line); j++ {
			scanned++
			if scanned > 8192 {
				return -1, false, arrow
			}
			switch line[j] {
			case '(':
				parens++
			case ')':
				parens = max(0, parens-1)
			case '[':
				brackets++
			case ']':
				brackets = max(0, brackets-1)
			case '{', '}', ';', '=', ',':
				if parens != 0 || brackets != 0 {
					continue
				}
				if line[j] == '{' {
					return base + j, false, arrow
				}
				if line[j] == '=' && j+1 < len(line) && line[j+1] == '>' {
					arrow = true
					j++
					continue
				}
				return -1, line[j] == ';', arrow
			}
		}
		base += len(line) + 1
	}
	return -1, false, arrow
}
