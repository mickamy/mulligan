package detect

import "strings"

// segments splits a command line into simple commands, breaking on
// unquoted ;, &, |, &&, ||, and newlines. Quoting is POSIX-ish: single
// quotes are literal, backslash escapes the next character, and double
// quotes group characters (with backslash escapes inside).
func segments(s string) [][]string {
	var (
		segs   [][]string
		tokens []string
		cur    strings.Builder
		open   bool // a token is being built; tracks empty quoted tokens like ''
	)

	endToken := func() {
		if open {
			tokens = append(tokens, cur.String())
			cur.Reset()
			open = false
		}
	}
	endSegment := func() {
		endToken()

		if len(tokens) > 0 {
			segs = append(segs, tokens)
			tokens = nil
		}
	}

	r := []rune(s)
	for i := 0; i < len(r); i++ {
		switch c := r[i]; c {
		case '\'':
			open = true

			for i++; i < len(r) && r[i] != '\''; i++ {
				cur.WriteRune(r[i])
			}
		case '"':
			open = true

			for i++; i < len(r) && r[i] != '"'; i++ {
				if r[i] == '\\' && i+1 < len(r) {
					i++
				}

				cur.WriteRune(r[i])
			}
		case '\\':
			open = true

			if i+1 < len(r) {
				i++
				cur.WriteRune(r[i])
			}
		case ' ', '\t':
			endToken()
		case ';', '\n', '&', '|':
			endSegment()

			if (c == '&' || c == '|') && i+1 < len(r) && r[i+1] == c {
				i++
			}
		default:
			open = true

			cur.WriteRune(c)
		}
	}

	endSegment()

	return segs
}
