// styles.go

package ui

import "github.com/charmbracelet/lipgloss"

// The semantic palette adapts to the terminal's light/dark background so the
// UI stays readable on both (T10). Each entry carries tuned pairs; the accent
// hue stays recognizable in both modes, only the neutrals shift.

var (
	// Accent — the single accent color (soft violet). Reserved for focused/active
	// chrome, the active tab, the primary CTA, and one key metric.
	ColorActiveBorder = lipgloss.AdaptiveColor{Light: "#6C4FE0", Dark: "#8B6DF0"}
	ColorAccent       = lipgloss.AdaptiveColor{Light: "#6C4FE0", Dark: "#8B6DF0"}
	// Version — cool teal, distinct from violet accent so the build tag pops.
	ColorVersion      = lipgloss.AdaptiveColor{Light: "#0F7A8A", Dark: "#4ECFCF"}
	ColorDanger       = lipgloss.AdaptiveColor{Light: "#B3413E", Dark: "#CC615E"}

	// Monochrome scale (grays) — canvas, text, hairline borders, subtle surfaces.
	// Slightly warmer muted and deeper selected surface for better hierarchy.
	ColorText       = lipgloss.AdaptiveColor{Light: "#26292F", Dark: "#E7E9F2"}
	ColorMuted      = lipgloss.AdaptiveColor{Light: "#6A7080", Dark: "#8B91A3"}
	ColorFieldKey   = lipgloss.AdaptiveColor{Light: "#4A5064", Dark: "#AEB4C7"}
	ColorFieldValue = lipgloss.AdaptiveColor{Light: "#26292F", Dark: "#E7E9F2"}
	ColorBgDark     = lipgloss.AdaptiveColor{Light: "#F5F6FA", Dark: "#0E0F14"}
	ColorBorder     = lipgloss.AdaptiveColor{Light: "#C9CCD6", Dark: "#2A2E38"}
	ColorAccentSoft = lipgloss.AdaptiveColor{Light: "#EDE9FB", Dark: "#1F1A2E"}
	ColorSelectedBg = lipgloss.AdaptiveColor{Light: "#E4DEF7", Dark: "#252038"}
	// Modal surface sits slightly above the canvas — elevated, not a heavy panel.
	ColorModalBg          = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#161822"}
	ColorModalDangerBg    = lipgloss.AdaptiveColor{Light: "#F8EFF0", Dark: "#1C1416"}
	ColorModalBorder      = lipgloss.AdaptiveColor{Light: "#B7BDD0", Dark: "#3A3F52"}
	ColorButtonBg         = lipgloss.AdaptiveColor{Light: "#EDEFF5", Dark: "#1A1C26"}
	ColorButtonActiveBg   = lipgloss.AdaptiveColor{Light: "#6C4FE0", Dark: "#8B6DF0"}
	ColorButtonText       = lipgloss.AdaptiveColor{Light: "#3A3F52", Dark: "#C9CEDC"}
	ColorButtonActiveText = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#0E0B14"}
	ColorKeyChipBg        = lipgloss.AdaptiveColor{Light: "#EDE8FB", Dark: "#1A1830"}
	ColorKeyChipFg        = lipgloss.AdaptiveColor{Light: "#5B45C9", Dark: "#B8A9F0"}
	ColorModalTitle       = lipgloss.AdaptiveColor{Light: "#4C3FA0", Dark: "#D4CCF7"}
	ColorAlertBg          = lipgloss.AdaptiveColor{Light: "#F6E3E3", Dark: "#2A1515"}
	ColorAlertFg          = lipgloss.Color("#F0A0A0")
	ColorProgressTrack    = lipgloss.AdaptiveColor{Light: "#C9CCD6", Dark: "#2A2E38"}
	ColorProgressFill     = lipgloss.AdaptiveColor{Light: "#6C4FE0", Dark: "#8B6DF0"}
	ColorDangerTitle      = lipgloss.AdaptiveColor{Light: "#B3414A", Dark: "#F07178"}

	// Scrollbar — track almost invisible, thumb readable but not loud.
	ColorScrollbarTrack = lipgloss.AdaptiveColor{Light: "#DDDFE8", Dark: "#2A2E3A"}
	ColorScrollbarThumb = lipgloss.AdaptiveColor{Light: "#8A83C4", Dark: "#6B63A8"}

	// Semantic status colors — restrained and desaturated (functional, not decorative).
	ColorRunning = lipgloss.AdaptiveColor{Light: "#2E8B66", Dark: "#4FAE86"}
	ColorStopped = lipgloss.AdaptiveColor{Light: "#B3413E", Dark: "#CC615E"}
	ColorWarning = lipgloss.AdaptiveColor{Light: "#A87B22", Dark: "#D6A241"}
	ColorDir     = lipgloss.Color("#7E90B4")

	// Log colors — default info/debug are muted gray, not color.
	ColorLogTime  = lipgloss.AdaptiveColor{Light: "#7A8095", Dark: "#6E7488"}
	ColorLogError = lipgloss.AdaptiveColor{Light: "#B3413E", Dark: "#CC615E"}
	ColorLogWarn  = lipgloss.AdaptiveColor{Light: "#A5771F", Dark: "#D6A241"}
	ColorLogInfo  = lipgloss.Color("#969CAE")
	ColorLogDebug = lipgloss.Color("#6E7488")
	// Line numbers: quieter than body text, slight surface so they read as gutter.
	ColorLogGutterFg  = lipgloss.Color("#4E5466")
	ColorLogGutterBg  = lipgloss.Color("#12131A")
	ColorLogGutterSep = lipgloss.Color("#2A2E3A")
	ColorSearchBg     = lipgloss.Color("#3A2F12")
	ColorSearchFg     = lipgloss.Color("#E6C982")
	ColorCursorBg     = lipgloss.Color("#22323F")
	ColorCursorFg     = lipgloss.Color("#A9D8E8")
)

type Styles struct {
	Header           lipgloss.Style
	Footer           lipgloss.Style
	Progress         lipgloss.Style
	Sidebar          lipgloss.Style
	SidebarFocused   lipgloss.Style
	SidebarActive    lipgloss.Style
	SidebarItem      lipgloss.Style
	Workspace        lipgloss.Style
	WorkspaceFocused lipgloss.Style
	TabBar           lipgloss.Style
	TabActive        lipgloss.Style
	TabInactive      lipgloss.Style
	TableHeader      lipgloss.Style
	TableRow         lipgloss.Style
	TableRowSelected lipgloss.Style
	ModalBox         lipgloss.Style
	ModalDangerBox   lipgloss.Style
	LogsBox          lipgloss.Style
	StatusRunning    lipgloss.Style
	StatusStopped    lipgloss.Style
	StatusWarning    lipgloss.Style
	MutedText        lipgloss.Style
	AccentText       lipgloss.Style
	VersionText      lipgloss.Style
	ActivePane       lipgloss.Style
	InactivePane     lipgloss.Style
	CleanText        lipgloss.Style
	FieldKey         lipgloss.Style
	FieldValue       lipgloss.Style
	Button           lipgloss.Style
	ButtonActive     lipgloss.Style
	ButtonDanger     lipgloss.Style
	KeyHint          lipgloss.Style
	KeyChip          lipgloss.Style
	ModalTitle       lipgloss.Style
	ModalSeparator   lipgloss.Style
	ActionsLabel     lipgloss.Style
	AlertBanner      lipgloss.Style
	ProgressTrack    lipgloss.Style
	ProgressFill     lipgloss.Style
	ModalDangerTitle lipgloss.Style
	FileDir          lipgloss.Style
	FileRegular      lipgloss.Style
	LogTime          lipgloss.Style
	LogError         lipgloss.Style
	LogWarn          lipgloss.Style
	LogInfo          lipgloss.Style
	LogDebug         lipgloss.Style
	LogGutter        lipgloss.Style
	LogGutterSep     lipgloss.Style
	LogSearchHit     lipgloss.Style
	LogCursor        lipgloss.Style

	// Toast overlay styles (transient, auto-dismissing notifications).
	ToastBox     lipgloss.Style
	ToastInfo    lipgloss.Style
	ToastWarn    lipgloss.Style
	ToastError   lipgloss.Style
	ToastSuccess lipgloss.Style
}

// DefaultStyles returns the complete theme for the application: colors,
// borders, padding, and component styles. All components receive this via
// embedding or parameter so the theme is a single source of truth.
func DefaultStyles() Styles {
	return Styles{
		Header: lipgloss.NewStyle().
			Foreground(ColorText).
			Padding(0, 1),

		Footer: lipgloss.NewStyle().
			Foreground(ColorMuted).
			Padding(0, 1),

		Progress: lipgloss.NewStyle().
			Foreground(ColorProgressFill).
			Bold(true),
		ProgressTrack: lipgloss.NewStyle().
			Foreground(ColorProgressTrack),
		ProgressFill: lipgloss.NewStyle().
			Foreground(ColorProgressFill).
			Bold(true),

		AlertBanner: lipgloss.NewStyle().
			Foreground(ColorAlertFg).
			Background(ColorAlertBg).
			Bold(true).
			Padding(0, 1),

		ModalDangerTitle: lipgloss.NewStyle().
			Foreground(ColorDangerTitle).
			Bold(true).
			MarginBottom(1),

		Sidebar: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorBorder).
			Padding(0, 1),

		SidebarFocused: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorActiveBorder).
			Padding(0, 1),

		SidebarActive: lipgloss.NewStyle().
			Foreground(ColorAccent).
			Background(ColorAccentSoft).
			Bold(true),

		SidebarItem: lipgloss.NewStyle().
			Foreground(ColorText),

		Workspace: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorBorder).
			Padding(0, 1),

		WorkspaceFocused: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorActiveBorder).
			Padding(0, 1),

		TabBar: lipgloss.NewStyle().
			MarginBottom(1),

		TabActive: lipgloss.NewStyle().
			Foreground(ColorAccent).
			Background(ColorAccentSoft).
			Bold(true).
			Padding(0, 1),

		TabInactive: lipgloss.NewStyle().
			Foreground(ColorMuted).
			Padding(0, 1),

		TableHeader: lipgloss.NewStyle().
			Foreground(ColorAccent).
			Border(lipgloss.NormalBorder(), false, false, true, false).
			BorderForeground(ColorBorder).
			Bold(true),

		TableRow: lipgloss.NewStyle().
			Foreground(ColorText),

		TableRowSelected: lipgloss.NewStyle().
			Foreground(ColorText).
			Background(ColorSelectedBg).
			Bold(true),

		// Modals: soft rounded frame, muted border (not loud accent), airy padding.
		ModalBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorModalBorder).
			Background(ColorModalBg).
			Padding(1, 3),

		ModalDangerBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorDanger).
			Background(ColorModalDangerBg).
			Padding(1, 3),

		ModalTitle: lipgloss.NewStyle().
			Foreground(ColorModalTitle).
			Bold(true).
			MarginBottom(0),

		ModalSeparator: lipgloss.NewStyle().
			Foreground(ColorModalBorder),

		LogsBox: lipgloss.NewStyle().
			Foreground(ColorText),

		// Inline styles: only color/formatting, no layout — avoids ANSI width scans.
		StatusRunning: lipgloss.NewStyle().Foreground(ColorRunning).Inline(true),
		StatusStopped: lipgloss.NewStyle().Foreground(ColorStopped).Inline(true),
		StatusWarning: lipgloss.NewStyle().Foreground(ColorWarning).Inline(true),
		MutedText:     lipgloss.NewStyle().Foreground(ColorMuted).Inline(true),
		AccentText:    lipgloss.NewStyle().Foreground(ColorAccent).Inline(true),
		VersionText:   lipgloss.NewStyle().Foreground(ColorVersion).Bold(true).Inline(true),
		CleanText:     lipgloss.NewStyle().Foreground(ColorText).Inline(true),
		FieldKey:      lipgloss.NewStyle().Foreground(ColorFieldKey).Inline(true),
		FieldValue:    lipgloss.NewStyle().Foreground(ColorFieldValue).Inline(true),

		Button: lipgloss.NewStyle().
			Foreground(ColorButtonText).
			Background(ColorButtonBg).
			Padding(0, 2).
			Border(lipgloss.HiddenBorder()),
		ButtonActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorButtonActiveText).
			Background(ColorButtonActiveBg).
			Padding(0, 2).
			Border(lipgloss.HiddenBorder()),
		ButtonDanger: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#0E0B14")).
			Background(ColorDanger).
			Padding(0, 2).
			Border(lipgloss.HiddenBorder()),

		KeyHint: lipgloss.NewStyle().
			Foreground(ColorMuted),
		KeyChip: lipgloss.NewStyle().
			Foreground(ColorKeyChipFg).
			Background(ColorKeyChipBg).
			Padding(0, 1),
		ActionsLabel: lipgloss.NewStyle().
			Foreground(ColorFieldKey).
			Bold(true),

		FileDir: lipgloss.NewStyle().
			Foreground(ColorDir).
			Bold(true),
		FileRegular: lipgloss.NewStyle().
			Foreground(ColorText),

		// Inline styles for log levels and toasts.
		LogTime:  lipgloss.NewStyle().Foreground(ColorLogTime).Inline(true),
		LogError: lipgloss.NewStyle().Foreground(ColorLogError).Inline(true),
		LogWarn:  lipgloss.NewStyle().Foreground(ColorLogWarn).Inline(true),
		LogInfo:  lipgloss.NewStyle().Foreground(ColorLogInfo).Inline(true),
		LogDebug: lipgloss.NewStyle().Foreground(ColorLogDebug).Inline(true),
		// Quiet gutter: dim numbers on a slightly darker strip, right-aligned.
		LogGutter: lipgloss.NewStyle().
			Foreground(ColorLogGutterFg).
			Background(ColorLogGutterBg).
			Width(6).
			Align(lipgloss.Right),
		LogGutterSep: lipgloss.NewStyle().
			Foreground(ColorLogGutterSep).
			Background(ColorLogGutterBg),
		LogSearchHit: lipgloss.NewStyle().Foreground(ColorSearchFg).Background(ColorSearchBg),
		LogCursor:    lipgloss.NewStyle().Foreground(ColorCursorFg).Background(ColorCursorBg),

		ActivePane: lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(ColorActiveBorder).
			Padding(0, 1),

		InactivePane: lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(ColorBorder).
			Padding(0, 1),

		ToastBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorBorder).
			Background(ColorModalBg).
			Padding(0, 1),
		// Inline styles for toasts.
		ToastInfo:    lipgloss.NewStyle().Foreground(ColorLogInfo).Inline(true),
		ToastWarn:    lipgloss.NewStyle().Foreground(ColorWarning).Inline(true),
		ToastError:   lipgloss.NewStyle().Foreground(ColorDanger).Inline(true),
		ToastSuccess: lipgloss.NewStyle().Foreground(ColorRunning).Inline(true),
	}
}
