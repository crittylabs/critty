package tui

import (
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/util"
)

// Syntax beyond CommonMark, with the priority each has in every parser that
// recognizes it.  Goldmark's own parsers use multiples of 100.
var (
	mathSyntax          = util.Prioritized[parser.InlineParser](mathParser{}, 50)
	wikiLinkSyntax      = util.Prioritized[parser.InlineParser](markdownWikiLinkParser{}, 150)
	highlightSyntax     = util.Prioritized[parser.InlineParser](markdownHighlightParser{}, 501)
	strikethroughSyntax = util.Prioritized[parser.InlineParser](markdownStrikethroughParser{}, 502)
	commentSyntax       = util.Prioritized[parser.InlineParser](obsidianCommentParser{}, 510)
	tagSyntax           = util.Prioritized[parser.InlineParser](markdownTagParser{}, 520)

	locatedFenceSyntax = util.Prioritized[parser.BlockParser](locatedFenceParser{parser.NewFencedCodeBlockParser()}, 699)
	commentBlockSyntax = util.Prioritized[parser.BlockParser](obsidianCommentBlockParser{}, 898)
)

// Each parser recognizes only the syntax its consumer acts on.
var (
	// markdownBlockParser finds the block structure of a document.
	markdownBlockParser = parser.New(
		parser.WithExtensions(extension.TableParser, extension.NewFootnoteParser()),
		parser.WithBlockParsers(
			locatedFenceSyntax,
			util.Prioritized[parser.BlockParser](calloutQuoteParser{parser.NewBlockquoteParser()}, 799),
			util.Prioritized[parser.BlockParser](detailsTagParser{}, 899),
			commentBlockSyntax),
		parser.WithInlineParsers(wikiLinkSyntax, tagSyntax, highlightSyntax, strikethroughSyntax, commentSyntax))

	// markdownInlineParser parses only paragraph content.  A projected
	// heading or table cell cannot start a footnote definition after
	// classification by the block parser.
	markdownInlineParser = parser.New(parser.WithDefaultParsers(false),
		parser.WithBlockParsers(
			util.Prioritized[parser.BlockParser](projectedMarkdownParagraph{parser.NewParagraphParser()}, 998),
			util.Prioritized(parser.NewParagraphParser(), 1000)),
		parser.WithInlineParsers(
			mathSyntax,
			util.Prioritized[parser.InlineParser](sourceInlineParser{parser.NewCodeSpanParser()}, 100),
			wikiLinkSyntax,
			util.Prioritized[parser.InlineParser](sourceInlineParser{parser.NewLinkParser()}, 200),
			util.Prioritized(parser.NewAutoLinkParser(), 300),
			util.Prioritized(parser.NewRawHTMLParser(), 400),
			util.Prioritized(parser.NewEmphasisParser(), 500),
			highlightSyntax, strikethroughSyntax, commentSyntax, tagSyntax),
		parser.WithExtensions(extension.LinkifyParser, extension.NewFootnoteParser()))

	// markdownReferenceParser finds images and math, keeping math contents
	// literal.
	markdownReferenceParser = parser.New(
		parser.WithBlockParsers(commentBlockSyntax),
		parser.WithInlineParsers(mathSyntax, wikiLinkSyntax, commentSyntax))

	// markdownLinkParser finds link destinations, including bare URLs.
	markdownLinkParser = parser.New(
		parser.WithExtensions(extension.LinkifyParser, extension.NewFootnoteParser()),
		parser.WithInlineParsers(wikiLinkSyntax))

	// markdownMermaidParser finds fenced diagrams and their source bounds.
	markdownMermaidParser = parser.New(parser.WithBlockParsers(locatedFenceSyntax, commentBlockSyntax))

	// inlineHighlightParser styles one line of comment or diff text.
	inlineHighlightParser = parser.New(
		parser.WithExtensions(extension.LinkifyParser),
		parser.WithInlineParsers(mathSyntax, strikethroughSyntax))
)
