// toast.go — transient, auto-dismissing notifications rendered as a top-right
// overlay. Toasts never change chrome heights (they are purely composited over
// the finished layout), so the footer/sidebar/workspace mouse math is untouched.

package ui

import (
	"fmt"
	"strings"
	"time"

	"dockerman/internal/domain"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// toastCapVisible bounds how many toasts are shown at once so a storm of
// notifications cannot cover the whole screen.
const toastCapVisible = 4

// toastCapHistory bounds how many toasts are retained for review.
const toastCapHistory = 50

// toastDefaultTTL is how long an informational toast stays up before the
// tick prunes it.
const toastDefaultTTL = 4 * time.Second

// toastTTLFor returns the per-level lifetime: errors stay longer than the
// 4s default because a missed failure is far costlier than a missed notice.
func toastTTLFor(level domain.ToastLevel) time.Duration {
	switch level {
	case domain.ToastError:
		return 8 * time.Second
	case domain.ToastWarn:
		return 6 * time.Second
	default:
		return toastDefaultTTL
	}
}

// Toast is a single transient notification.
type Toast struct {
	Msg       string
	Level     domain.ToastLevel
	CreatedAt time.Time
	TTL       time.Duration
}

// ToastState holds the live toast queue and the review history. It is embedded
// in Model so every render path can reach it.
type ToastState struct {
	queue   []Toast
	history []Toast
}

// notify pushes a toast and also mirrors the message into statusNotification so
// the existing footer + the many tests that assert on statusNotification keep
// passing (back-compat — do not remove the field). Errors also ring the
// terminal bell once (via a pending BEL in the next rendered frame), so a
// failed operation is audible even when the user is looking away.
func (m *Model) notify(level domain.ToastLevel, msg string) {
	m.statusNotification = msg
	m.statusLevel = level
	if level == domain.ToastError {
		m.bellPending = true
	}
	if msg == "" {
		return
	}
	now := time.Now()
	m.queue = append(m.queue, Toast{Msg: msg, Level: level, CreatedAt: now, TTL: toastTTLFor(level)})
	if len(m.queue) > toastCapVisible {
		m.queue = m.queue[len(m.queue)-toastCapVisible:]
	}
	m.history = append(m.history, Toast{Msg: msg, Level: level, CreatedAt: now, TTL: toastDefaultTTL})
	if len(m.history) > toastCapHistory {
		m.history = m.history[len(m.history)-toastCapHistory:]
	}
	m.statusNotification = msg
}

// notifyInfo/Warn/Error/Success are concise aliases used across the key paths.
func (m *Model) notifyInfo(msg string)  { m.notify(domain.ToastInfo, msg) }
func (m *Model) notifyWarn(msg string)  { m.notify(domain.ToastWarn, msg) }
func (m *Model) notifyError(msg string) { m.notify(domain.ToastError, msg) }
func (m *Model) notifySuccess(msg string) {
	m.notify(domain.ToastSuccess, msg)
}

// dismissToast removes the toast at index i from the visible queue (e.g. when
// the user presses a key to clear it). Out-of-range indices are ignored.
func (m *Model) dismissToast(i int) {
	if i < 0 || i >= len(m.queue) {
		return
	}
	m.queue = append(m.queue[:i], m.queue[i+1:]...)
}

// clearToasts empties the visible queue without touching history.
func (m *Model) clearToasts() {
	m.queue = nil
}

// pruneExpiredToasts drops any toast whose TTL has elapsed. Called from the
// toastTickMsg handler every 700ms.
func (m *Model) pruneExpiredToasts(now time.Time) {
	if len(m.queue) == 0 {
		return
	}
	kept := m.queue[:0]
	for _, t := range m.queue {
		if now.Sub(t.CreatedAt) < t.TTL {
			kept = append(kept, t)
		}
	}
	m.queue = kept
}

// toastTickMsg drives the periodic expiry of toasts.
type toastTickMsg time.Time

// everyToastTick schedules the next toast-prune tick.
func (m *Model) everyToastTick() tea.Cmd {
	return tea.Every(700*time.Millisecond, func(t time.Time) tea.Msg {
		return toastTickMsg(t)
	})
}

// toastStyle returns the per-level border/accent style for a toast.
func (m *Model) toastStyle(level domain.ToastLevel) lipgloss.Style {
	switch level {
	case domain.ToastWarn:
		return m.styles.ToastWarn
	case domain.ToastError:
		return m.styles.ToastError
	case domain.ToastSuccess:
		return m.styles.ToastSuccess
	default:
		return m.styles.ToastInfo
	}
}

// toastBoxWidth is the inner content width of a toast card (excluding border).
const toastBoxWidth = 40

// renderToasts builds the stacked toast cards, each right-aligned to termWidth
// so the caller can composite them over the existing layout. It returns "" when
// no toast is visible so callers can skip compositing entirely.
func (m *Model) renderToasts() string {
	if len(m.queue) == 0 {
		return ""
	}

	boxWidth := toastBoxWidth
	maxW := m.termWidth - 2
	if boxWidth > maxW {
		boxWidth = maxW
	}
	if boxWidth < 20 {
		boxWidth = 20
	}

	leftPad := m.termWidth - (boxWidth + 4)
	if leftPad < 0 {
		leftPad = 0
	}

	var lines []string
	for _, t := range m.queue {
		body := lipgloss.NewStyle().Width(boxWidth).Render(truncateString(t.Msg, boxWidth))
		label := m.toastStyle(t.Level).Render(fmt.Sprintf("[%s]", t.Level.String()))
		row := lipgloss.JoinHorizontal(lipgloss.Center, label, " ", body)
		card := m.styles.ToastBox.Width(boxWidth + 4).Render(row)
		for _, l := range strings.Split(card, "\n") {
			lines = append(lines, strings.Repeat(" ", leftPad)+l)
		}
		// A blank gap line between stacked cards.
		lines = append(lines, "")
	}

	return strings.Join(lines, "\n")
}

// toastRowHeight is the rendered height of one toast card (content + border)
// plus the blank gap line that separates stacked cards.
const toastRowHeight = 4

// toastHitAt reports the index of the visible toast whose card contains the
// screen position (x, y), or -1 when the click misses the overlay. Mirrors the
// geometry of renderToasts: cards are right-aligned, stacked from row 0 with a
// blank gap line between them.
func (m *Model) toastHitAt(x, y int) int {
	if len(m.queue) == 0 || y < 0 {
		return -1
	}
	boxWidth := toastBoxWidth
	maxW := m.termWidth - 2
	if boxWidth > maxW {
		boxWidth = maxW
	}
	if boxWidth < 20 {
		boxWidth = 20
	}
	leftPad := m.termWidth - (boxWidth + 4)
	if leftPad < 0 {
		leftPad = 0
	}
	if x < leftPad || x >= leftPad+boxWidth+4 {
		return -1
	}
	idx := y / toastRowHeight
	if idx >= len(m.queue) {
		return -1
	}
	// The last row of each card block is the blank gap: clicks there pass
	// through to the UI underneath.
	if y%toastRowHeight == toastRowHeight-1 {
		return -1
	}
	return idx
}

// composeToasts overlays the toast cards onto base (an already-rendered,
// termWidth×termHeight layout) without changing any chrome heights. The cards
// occupy the top-right; every other column of base is left untouched.
func (m *Model) composeToasts(base string) string {
	toasts := m.renderToasts()
	if toasts == "" {
		return base
	}

	boxWidth := toastBoxWidth
	maxW := m.termWidth - 2
	if boxWidth > maxW {
		boxWidth = maxW
	}
	if boxWidth < 20 {
		boxWidth = 20
	}
	leftPad := m.termWidth - (boxWidth + 4)
	if leftPad < 0 {
		leftPad = 0
	}
	startCol := leftPad
	endCol := leftPad + boxWidth + 4

	baseLines := strings.Split(base, "\n")
	toastLines := strings.Split(toasts, "\n")
	for i := 0; i < len(baseLines) && i < len(toastLines); i++ {
		if strings.TrimSpace(toastLines[i]) == "" {
			continue
		}
		baseLines[i] = replaceDisplayRange(baseLines[i], startCol, endCol, toastLines[i])
	}
	return strings.Join(baseLines, "\n")
}
