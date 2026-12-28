package syntax

import (
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

func init() {
	lexers.Register(chroma.MustNewLexer(&chroma.Config{
		Name:      "Go Module",
		Aliases:   []string{"gomod", "go.mod"},
		Filenames: []string{"go.mod"},
		Priority:  2, // Prefer go.mod over AMPL's *.mod.
	}, goModRules))
}

func goModRules() chroma.Rules {
	const blockDirectives = `module|require|exclude|replace|retract|godebug|tool|ignore`
	const goVersion = `1\.[0-9]+(?:\.[0-9]+|(?:beta|rc)[0-9]+)?`
	const wordEnd = `(?=[ \t\r\n()\[\]{},]|//|$)`
	return chroma.Rules{
		"root": {
			{Pattern: `^([ \t]*)(go)([ \t]+)(` + goVersion + `)` + wordEnd, Type: chroma.ByGroups(chroma.Text, chroma.Keyword, chroma.Text, chroma.LiteralNumber)},
			{Pattern: `^([ \t]*)(toolchain)([ \t]+)(default|go(?:1|` + goVersion + `)(?:-[\w.-]+)?)` + wordEnd, Type: chroma.ByGroups(chroma.Text, chroma.Keyword, chroma.Text, chroma.LiteralNumber)},
			{Pattern: `^([ \t]*)(` + blockDirectives + `)([ \t]*)(\()`, Type: chroma.ByGroups(chroma.Text, chroma.Keyword, chroma.Text, chroma.Punctuation), Mutator: chroma.Push("block")},
			{Pattern: `^([ \t]*)(` + blockDirectives + `|go|toolchain)` + wordEnd, Type: chroma.ByGroups(chroma.Text, chroma.Keyword)},
			chroma.Include("tokens"),
		},
		"block": {
			{Pattern: `\)`, Type: chroma.Punctuation, Mutator: chroma.Pop(1)},
			chroma.Include("tokens"),
		},
		"tokens": {
			{Pattern: `//[^\r\n]*`, Type: chroma.CommentSingle},
			{Pattern: `"(?:[^"\\\r\n]|\\[^\r\n])*"`, Type: chroma.LiteralStringDouble},
			{Pattern: "`[^`\\r\\n]*`", Type: chroma.LiteralStringBacktick},
			{Pattern: `=>` + wordEnd, Type: chroma.Operator},
			{Pattern: `[()\[\]{},]`, Type: chroma.Punctuation},
			// Pseudo-versions and +incompatible use the same syntax as other SemVer suffixes.
			{Pattern: `v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?` + wordEnd, Type: chroma.LiteralNumber},
			{Pattern: `\n|[ \t\r]+`, Type: chroma.Text},
			{Pattern: `(?:[^ \t\r\n()\[\]{},/]|/(?!/))+`, Type: chroma.Text},
		},
	}
}
