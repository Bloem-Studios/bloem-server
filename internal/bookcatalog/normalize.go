package bookcatalog

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// unabridged matches a trailing "(Unabridged)" or "[Unabridged]" that Apple
// adds to audiobook titles.
var unabridged = regexp.MustCompile(`(?i)\s*[(\[]\s*unabridged\s*[)\]]\s*$`)

// NormalizeTitle reduces a title to a comparison form: a trailing
// "(Unabridged)" dropped, subtitle cut at the first ":" or " - ", accents and
// punctuation dropped, lower-cased, a leading "the", "a" or "an" removed.
func NormalizeTitle(s string) string {
	s = unabridged.ReplaceAllString(s, "")
	if i := strings.Index(s, ":"); i >= 0 {
		s = s[:i]
	}
	if i := strings.Index(s, " - "); i >= 0 {
		s = s[:i]
	}
	n := fold(s)
	for _, article := range []string{"the ", "a ", "an "} {
		if strings.HasPrefix(n, article) {
			return strings.TrimSpace(n[len(article):])
		}
	}
	return n
}

// NormalizeAuthor reduces an author name to a comparison form. Runs of
// single-letter initials are joined so "J. R. R. Tolkien" matches "J.R.R.
// Tolkien".
func NormalizeAuthor(s string) string {
	fields := strings.Fields(fold(s))
	var out []string
	var initials strings.Builder
	flush := func() {
		if initials.Len() > 0 {
			out = append(out, initials.String())
			initials.Reset()
		}
	}
	for _, f := range fields {
		if len([]rune(f)) == 1 {
			initials.WriteString(f)
			continue
		}
		flush()
		out = append(out, f)
	}
	flush()
	return strings.Join(out, " ")
}

// BookKey identifies a book for de-duplication: the normalized title plus the
// first normalized author.
func BookKey(b Book) string {
	author := ""
	if len(b.Authors) > 0 {
		author = NormalizeAuthor(b.Authors[0])
	}
	return NormalizeTitle(b.Title) + "\x00" + author
}

// fold decomposes, drops combining marks, lower-cases, keeps letters and
// digits of any script and collapses everything else to single spaces.
// Punctuation inside a word ("J.R.R.", "don't") is dropped, not turned into a
// space.
func fold(s string) string {
	var b strings.Builder
	space := false
	for _, r := range norm.NFKD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(unicode.ToLower(r))
		case unicode.IsSpace(r) || r == '-' || r == '_' || r == ',' || r == ';' || r == '/' || r == '(' || r == ')':
			space = true
		}
	}
	return b.String()
}
