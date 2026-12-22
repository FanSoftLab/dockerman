package ui

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"dockerman/internal/domain"
)

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func humanBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func humanizeAge(t time.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func formatVolumeSize(b int64) string {
	if b < 0 {
		return "n/a"
	}
	return formatBytes(b)
}

func expandPath(path string) string {
	if path == "" || !strings.HasPrefix(path, "~") {
		return path
	}

	home := os.Getenv("HOME")
	if home == "" {
		usr, err := user.Current()
		if err != nil {
			return path
		}
		home = usr.HomeDir
	}
	if home == "" {
		return path
	}

	return filepath.Join(home, strings.TrimPrefix(path, "~"))
}

func normalizeUserPath(p string) string {
	if p == "" {
		return p
	}
	p = expandPath(p)
	if !filepath.IsAbs(p) {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
	}
	return p
}

func defaultSortPrefs() domain.SortPrefs {
	mk := func(col int) domain.SortState { return domain.SortState{Column: col, Asc: true} }
	return domain.SortPrefs{
		Containers: mk(1),
		Images:     mk(1),
		Networks:   mk(1),
		Volumes:    mk(0),
		Compose:    mk(0),
		Processes:  mk(0),
	}
}

const resourceHistoryCap = 300

const eventBufferCap = 500

func splitLogLines(text string) []string {
	raw := strings.Split(text, "\n")
	if len(raw) > 0 && raw[len(raw)-1] == "" {
		raw = raw[:len(raw)-1]
	}
	return raw
}

// isANSIEscape reports whether the rune slice starting at i is an SGR/CSI
// escape sequence (ESC [ ... <final>). It returns the number of runes the
// sequence occupies (including the ESC) so callers can copy it verbatim.
func isANSIEscape(s []rune, i int) int {
	if i >= len(s) || s[i] != '\x1b' {
		return 0
	}
	if i+1 < len(s) && s[i+1] == '[' {
		j := i + 2
		for j < len(s) {
			if s[j] >= '@' && s[j] <= '~' {
				return j - i + 1
			}
			j++
		}
	}
	return 0
}

// replaceDisplayRange returns s with the runes occupying display columns
// [startCol, endCol) replaced by replacement. ANSI escape sequences are copied
// verbatim and do not count toward column position, so color codes spanning the
// replaced region stay intact. It is used to composite the toast overlay onto
// an already-rendered layout line without disturbing the chrome heights.
func replaceDisplayRange(s string, startCol, endCol int, replacement string) string {
	if endCol <= startCol {
		return s
	}
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s) + len(replacement))
	col := 0
	inserted := false
	for i := 0; i < len(runes); {
		if n := isANSIEscape(runes, i); n > 0 {
			b.WriteString(string(runes[i : i+n]))
			i += n
			continue
		}
		if col == startCol && !inserted {
			b.WriteString(replacement)
			inserted = true
		}
		if col < startCol || col >= endCol {
			b.WriteRune(runes[i])
		}
		col++
		i++
	}
	if col <= startCol && !inserted {
		b.WriteString(replacement)
	}
	return b.String()
}

// writePrivateFile writes data to a file that only the user can read. Env
// exports and reports can contain secrets. os.WriteFile applies its mode only
// to new files, so an existing file is restricted before the data goes in.
func writePrivateFile(path string, data []byte) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err = f.Write(data)
	return err
}
