// Package linkwrap defines an analyzer for links that break across comment lines.
package linkwrap

import (
	"go/ast"
	"go/doc/comment"
	"go/token"
	"regexp"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// Analyzer reports each link in a // comment whose bracketed text starts on one line and ends on a
// later one. A bracketed span is a link when its text, with each line break read as a space, names
// a link definition in the same comment, which is what pkg.go.dev renders as a link. Test files are
// checked.
//
// Two kinds of bracketed span are never reported:
//   - one that names no link definition in its comment, which renders as plain text
//   - one that starts on a code block line, where a tab follows the //
//
// A comment group holding a /* */ comment is not checked.
var Analyzer = &analysis.Analyzer{
	Name: "linkwrap",
	Doc:  "report links that break across comment lines",
	Run:  run,
}

// bracketed matches a bracketed span that holds no bracket of its own, which is the span a doc
// comment parser closes at a ] after the nearest [.
var bracketed = regexp.MustCompile(`\[[^\[\]]*\]`)

// line is one // comment of a group as the doc comment parser reads it. It holds the comment, its
// text after the // and the one space that may follow it, and the number of bytes of its source
// before that text, two or three.
type line struct {
	comment *ast.Comment
	text    string
	prefix  int
}

// run checks every comment group in the files of pass's package.
func run(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		for _, group := range file.Comments {
			checkGroup(pass, group)
		}
	}
	return nil, nil
}

// checkGroup reports each link in group that breaks across lines.
func checkGroup(pass *analysis.Pass, group *ast.CommentGroup) {
	lines := make([]line, 0, len(group.List))
	texts := make([]string, 0, len(group.List))
	for _, c := range group.List {
		if !strings.HasPrefix(c.Text, "//") {
			return
		}
		rest, prefix := strings.TrimPrefix(c.Text, "//"), 2
		if after, found := strings.CutPrefix(rest, " "); found {
			rest, prefix = after, 3
		}
		lines = append(lines, line{comment: c, text: rest, prefix: prefix})
		texts = append(texts, rest)
	}
	text := strings.Join(texts, "\n")

	definitions := map[string]bool{}
	for _, definition := range (&comment.Parser{}).Parse(text).Links {
		definitions[definition.Text] = true
	}
	if len(definitions) == 0 {
		return
	}

	for _, span := range bracketed.FindAllStringIndex(text, -1) {
		inner := text[span[0]+1 : span[1]-1]
		if !strings.Contains(inner, "\n") || strings.Contains(inner, "\n\n") {
			continue
		}
		key := linkText(inner)
		if !definitions[key] {
			continue
		}
		index := strings.Count(text[:span[0]], "\n")
		if strings.HasPrefix(lines[index].text, "\t") {
			continue
		}
		column := span[0] - (strings.LastIndexByte(text[:span[0]], '\n') + 1)
		position := lines[index].comment.Slash + token.Pos(lines[index].prefix+column)
		pass.Reportf(position, "link [%s] breaks across comment lines", key)
	}
}

// linkText returns the text a doc comment parser looks up for a bracketed span whose source is
// inner, which is its lines, each trimmed of surrounding white space and joined by single spaces.
func linkText(inner string) string {
	parts := strings.Split(inner, "\n")
	for i, part := range parts {
		parts[i] = strings.TrimSpace(part)
	}
	return strings.Join(parts, " ")
}
