package ui

import "strings"

// stripUnsafeEscapes removes terminal control sequences except SGR (colors).
// Logs, file names and labels come from containers. An OSC sequence in them
// could write to the clipboard, and a cursor command could fake the screen.
func stripUnsafeEscapes(s string) string {
	i := nextUnsafe(s, 0)
	if i < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	start := 0
	for i >= 0 {
		b.WriteString(s[start:i])
		start = i + unsafeLen(s[i:])
		i = nextUnsafe(s, start)
	}
	b.WriteString(s[start:])
	return b.String()
}

// nextUnsafe returns the index of the next byte to remove, or -1.
func nextUnsafe(s string, i int) int {
	for i < len(s) {
		c := s[i]
		switch {
		case c == 0x1b:
			n := sgrLen(s[i:])
			if n == 0 {
				return i
			}
			i += n
		case c < 0x20 && c != '\n' && c != '\t', c == 0x7f:
			return i
		case c == 0xc2 && i+1 < len(s) && s[i+1] >= 0x80 && s[i+1] <= 0x9f:
			return i // C1 controls, the 8-bit forms of ESC [ and ESC ]
		default:
			i++
		}
	}
	return -1
}

// sgrLen returns the length of a color sequence at the start of s, or 0.
func sgrLen(s string) int {
	if len(s) < 3 || s[1] != '[' {
		return 0
	}
	for i := 2; i < len(s); i++ {
		switch c := s[i]; {
		case c == 'm':
			return i + 1
		case c >= '0' && c <= '9', c == ';', c == ':':
		default:
			return 0
		}
	}
	return 0
}

// unsafeLen returns how many bytes to drop at the start of s. An unterminated
// sequence loses only its introducer, so it cannot hide the text after it.
func unsafeLen(s string) int {
	var intro byte
	const body = 2 // bytes before the parameters
	switch {
	case s[0] == 0x1b && len(s) > 1:
		intro = s[1]
	case s[0] == 0xc2:
		intro = s[1] - 0x40
	default:
		return 1
	}
	switch intro {
	case '[':
		for i := body; i < len(s); i++ {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				return i + 1
			}
			if s[i] < 0x20 || s[i] > 0x7e {
				break
			}
		}
		return body
	case ']', 'P', 'X', '^', '_':
		for i := body; i < len(s) && s[i] != '\n'; i++ {
			switch {
			case s[i] == 0x07:
				return i + 1
			case s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\':
				return i + 2
			case s[i] == 0xc2 && i+1 < len(s) && s[i+1] == 0x9c:
				return i + 2
			}
		}
		return body
	}
	if s[0] == 0x1b && (intro < 0x20 || intro > 0x7e) {
		return 1
	}
	return body
}
