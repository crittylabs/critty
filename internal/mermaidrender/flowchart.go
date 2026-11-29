package mermaidrender

import (
	"regexp"
	"strings"
)

// Index ordinary flowchart statements. Only IDs also present in the rendered
// SVG can become targets. Prefer an explicit shape over an earlier edge use.
var (
	flowHeader   = regexp.MustCompile(`^(?:flowchart|graph)(?:[ \t]+(?:TB|TD|BT|LR|RL))?[ \t]*(?:;|$)`)
	flowID       = regexp.MustCompile(`^[\pL\pN_][\pL\pN_.]*(?:-[\pL\pN_.]+)*`)
	flowClass    = regexp.MustCompile(`^:::[\pL\pN_-]+`)
	flowTextEdge = regexp.MustCompile(`^(?:--|==|-\.)[ \t]+([^;\n]+?)[ \t]+(?:--+>|==+>|\.-+>)[ \t]*`)
	flowEdge     = regexp.MustCompile(`^(?:<?[-=.]{2,}[>ox]|---+|===+|-\.-|~~~|&)[ \t]*`)
)

type flowSources struct {
	nodes  map[string]int
	labels map[edgeLabel]int
}

type edgeLabel struct{ pair, text string }

func edgeLabelKey(pair, text string) edgeLabel {
	return edgeLabel{pair, strings.Join(strings.Fields(strings.Trim(text, `"`)), " ")}
}

func flowchartLines(source string) flowSources {
	line := 1
	frontmatter := false
	for source != "" {
		raw, remaining, _ := strings.Cut(source, "\n")
		header, _, _ := strings.Cut(raw, "%%")
		header = strings.TrimSpace(header)
		if header == "---" {
			frontmatter = !frontmatter
		} else if !frontmatter && header != "" {
			match := flowHeader.FindStringIndex(header)
			if match == nil {
				return flowSources{}
			}
			if header[match[1]-1] == ';' {
				source = source[strings.IndexByte(raw, ';')+1:]
			} else {
				source = remaining
				line++
			}
			break
		}
		line++
		source = remaining
	}
	lines := flowSources{nodes: make(map[string]int), labels: make(map[edgeLabel]int)}
	for source != "" {
		n := flowStatement(source, line, lines)
		line += strings.Count(source[:n], "\n")
		source = source[n:]
	}
	return lines
}

// Consume a statement including quoted or multiline labels. Unsupported
// directives are skipped as a unit so words in labels never become targets.
func flowStatement(s string, line int, lines flowSources) int {
	i := 0
	for i < len(s) {
		i += len(s[i:]) - len(strings.TrimLeft(s[i:], " \t\r"))
		id := flowID.FindString(s[i:])
		if id == "" {
			break
		}
		switch id {
		case "click", "style", "class", "classDef", "linkStyle", "subgraph", "end", "direction":
			return skipStatement(s)
		}
		i += len(id)
		i += len(s[i:]) - len(strings.TrimLeft(s[i:], " \t"))
		var close byte
		if i < len(s) {
			switch s[i] {
			case '[':
				close = ']'
			case '(':
				close = ')'
			case '{':
				close = '}'
			}
		}
		if close != 0 {
			lines.nodes[id] = line
			end := labelEnd(s, i, close)
			line += strings.Count(s[i:end], "\n")
			i = end
		} else if lines.nodes[id] == 0 {
			lines.nodes[id] = line
		}
		i += len(s[i:]) - len(strings.TrimLeft(s[i:], " \t"))
		if class := flowClass.FindString(s[i:]); class != "" {
			i += len(class)
			i += len(s[i:]) - len(strings.TrimLeft(s[i:], " \t"))
		}
		label, labelLine := "", line
		if edge := flowEdge.FindString(s[i:]); edge != "" {
			i += len(edge)
			if i < len(s) && s[i] == '|' {
				end := labelEnd(s, i, '|')
				if end > i+1 && s[end-1] == '|' {
					label = s[i+1 : end-1]
				}
				line += strings.Count(s[i:end], "\n")
				i = end
			}
		} else if match := flowTextEdge.FindStringSubmatch(s[i:]); match != nil {
			label = match[1]
			i += len(match[0])
		} else {
			break
		}
		if label != "" {
			to := flowID.FindString(strings.TrimLeft(s[i:], " \t"))
			if to != "" {
				key := edgeLabelKey("L_"+id+"_"+to, label)
				if previous, exists := lines.labels[key]; exists && previous != labelLine {
					labelLine = 0
				}
				lines.labels[key] = labelLine
			}
		}
	}
	if strings.HasPrefix(strings.TrimLeft(s[i:], " \t"), "%%") {
		if n := strings.IndexByte(s[i:], '\n'); n >= 0 {
			return i + n + 1
		}
	} else if n := strings.IndexAny(s[i:], ";\n"); n >= 0 {
		return i + n + 1
	}
	return len(s)
}

func labelEnd(s string, start int, close byte) int {
	depth := 1
	quoted := false
	for i := start + 1; i < len(s); i++ {
		switch {
		case s[i] == '"':
			quoted = !quoted
		case quoted:
			continue
		case s[i] == close:
			depth--
			if depth == 0 {
				return i + 1
			}
		case s[i] == s[start]:
			depth++
		}
	}
	return len(s)
}

func skipStatement(s string) int {
	if n := strings.IndexAny(s, ";\n"); n >= 0 {
		return n + 1
	}
	return len(s)
}
