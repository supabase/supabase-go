// Package wrap holds links that sit whole on one comment line and links that break across two.
package wrap

// A link whose text sits whole on one line is never reported, however long that text is, and
// neither is the line that defines it. [A link that sits whole on one line] is such a link.
//
// [A link that sits whole on one line]: https://example.com/whole

// want +1 `link \[a link that breaks across two lines\] breaks across comment lines`
// A link whose text starts on one line and ends on the next is reported, as (see [a link that
// breaks across two lines]) here is. The report sits at the opening bracket.
//
// [a link that breaks across two lines]: https://example.com/broken

// A bracketed span that names no link definition in its comment renders as plain text, so [a span
// that is not a link] is never reported, however it breaks.

// A link definition in one comment makes no link in another, so [a link defined in the next
// comment] renders as plain text here and is never reported.

// The definition of the link named in the comment above sits here, so this comment holds the
// [a link defined in the next comment] definition and no broken link.
//
// [a link defined in the next comment]: https://example.com/elsewhere

// A list item is linked text too, so a link that breaks across its lines is reported.
// want +1 `link \[a link in a list item\] breaks across comment lines`
//   - an item whose text runs on to a second line and carries [a link in
//     a list item] across the break, where the second line is indented
//
// [a link in a list item]: https://example.com/list

// A span that starts on a code block line is never reported, as a code block holds no link:
//
//	keys := set.Lookup([a link in a code
//	block]
//
// [a link in a code block]: https://example.com/code

// A bracket that no bracket closes, as in the range literal [2,7) or the interval [0, 1), is no
// span at all, however the line breaks after it.

// Whole is declared with a doc comment whose link sits on one line.
const Whole = 1

// Indented holds a comment that sits one tab in.
func Indented() {
	// want +1 `link \[a link in an indented comment\] breaks across comment lines`
	// An indented comment is checked as any other, so [a link in an indented
	// comment] is reported.
	//
	// [a link in an indented comment]: https://example.com/indented
}

/* A general comment and the line comments grouped with it are not checked, so a link that breaks
across two lines in either goes unreported. */
// That holds for [a link in a group with a general
// comment] too.
//
// [a link in a group with a general comment]: https://example.com/general
