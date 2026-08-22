// styles.go
package main

import "github.com/charmbracelet/lipgloss"

const (
	ColorActiveBorder     = lipgloss.Color("#8B6DF0")
	ColorRunning          = lipgloss.Color("#3CE6A0")
	ColorWarning          = lipgloss.Color("#FFC83D")
	ColorStopped          = lipgloss.Color("#FF6B61")
	ColorAccent           = lipgloss.Color("#5CF0E6")
	ColorDir              = lipgloss.Color("#8AB4E8")
	ColorMuted            = lipgloss.Color("#9AA0B5")
	ColorFieldKey         = lipgloss.Color("#B9C0D6")
	ColorFieldValue       = lipgloss.Color("#FFFFFF")
	ColorText             = lipgloss.Color("#F5F7FF")
	ColorBgDark           = lipgloss.Color("#0E0F14")
	ColorSelectedBg       = lipgloss.Color("#3A2F5C")
	ColorModalBg          = lipgloss.Color("#1B1826")
	ColorModalDangerBg    = lipgloss.Color("#4A1818")
	ColorButtonBg         = lipgloss.Color("#322B4A")
	ColorButtonActiveBg   = lipgloss.Color("#8B6DF0")
	ColorButtonText       = lipgloss.Color("#D7D2E8")
	ColorButtonActiveText = lipgloss.Color("#0E0B14")

	// Log colors
	ColorLogTime  = lipgloss.Color("#5CF0E6")
	ColorLogError = lipgloss.Color("#FF6B61")
	ColorLogWarn  = lipgloss.Color("#FFC83D")
	ColorLogInfo  = lipgloss.Color("#3CE6A0")
	ColorLogDebug = lipgloss.Color("#A98BF0")
	ColorSearchBg = lipgloss.Color("#5A4700")
	ColorSearchFg = lipgloss.Color("#FFE680")
	ColorCursorBg = lipgloss.Color("#2A4D75")
	ColorCursorFg = lipgloss.Color("#9FE3FF")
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
	ActivePane       lipgloss.Style
	InactivePane     lipgloss.Style
	CleanText        lipgloss.Style
	FieldKey         lipgloss.Style
	FieldValue       lipgloss.Style
	Button           lipgloss.Style
	ButtonActive     lipgloss.Style
	KeyHint          lipgloss.Style
	FileDir          lipgloss.Style
	FileRegular      lipgloss.Style
	LogTime          lipgloss.Style
	LogError         lipgloss.Style
	LogWarn          lipgloss.Style
	LogInfo          lipgloss.Style
	LogDebug         lipgloss.Style
	LogGutter        lipgloss.Style
	LogSearchHit     lipgloss.Style
	LogCursor        lipgloss.Style
}

func DefaultStyles() Styles {
	return Styles{
		Header: lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorText).
			Background(ColorBgDark).
			Padding(0, 1),

		Footer: lipgloss.NewStyle().
			Foreground(ColorMuted).
			Background(ColorBgDark).
			Padding(0, 1),

		Progress: lipgloss.NewStyle().
			Foreground(ColorAccent).
			Bold(true),

		Sidebar: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorMuted).
			Padding(0, 1),

		SidebarFocused: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorActiveBorder).
			Padding(0, 1),

		SidebarActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorAccent).
			Background(lipgloss.Color("#2A2438")),

		SidebarItem: lipgloss.NewStyle().
			Foreground(ColorText),

		Workspace: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorMuted).
			Padding(0, 1),

		WorkspaceFocused: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorActiveBorder).
			Padding(0, 1),

		TabBar: lipgloss.NewStyle().
			MarginBottom(1),

		TabActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorAccent).
			Background(lipgloss.Color("#3A2F5C")).
			Padding(0, 1),

		TabInactive: lipgloss.NewStyle().
			Foreground(ColorMuted).
			Padding(0, 1),

		TableHeader: lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorAccent).
			Border(lipgloss.NormalBorder(), false, false, true, false).
			BorderForeground(ColorMuted),

		TableRow: lipgloss.NewStyle().
			Foreground(ColorText),

		TableRowSelected: lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorText).
			Background(ColorSelectedBg),

		ModalBox: lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(ColorActiveBorder).
			Background(ColorModalBg).
			Padding(1, 2),

		ModalDangerBox: lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(ColorStopped).
			Background(lipgloss.Color("#4A181C")).
			Padding(1, 2),

		LogsBox: lipgloss.NewStyle().
			Foreground(ColorText),

		StatusRunning: lipgloss.NewStyle().Foreground(ColorRunning),
		StatusStopped: lipgloss.NewStyle().Foreground(ColorStopped),
		StatusWarning: lipgloss.NewStyle().Foreground(ColorWarning),
		MutedText:     lipgloss.NewStyle().Foreground(ColorMuted),
		AccentText:    lipgloss.NewStyle().Foreground(ColorAccent),
		CleanText:     lipgloss.NewStyle().Foreground(ColorText),
		FieldKey:      lipgloss.NewStyle().Foreground(ColorFieldKey),
		FieldValue:    lipgloss.NewStyle().Foreground(ColorFieldValue).Bold(true),

		Button: lipgloss.NewStyle().
			Foreground(ColorButtonText).
			Background(ColorButtonBg).
			Padding(0, 2).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorMuted),
		ButtonActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorButtonActiveText).
			Background(ColorButtonActiveBg).
			Padding(0, 2).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorButtonActiveBg),

		KeyHint: lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorAccent),

		FileDir: lipgloss.NewStyle().
			Foreground(ColorDir).
			Bold(true),
		FileRegular: lipgloss.NewStyle().
			Foreground(ColorText),

		LogTime:      lipgloss.NewStyle().Foreground(ColorLogTime),
		LogError:     lipgloss.NewStyle().Foreground(ColorLogError).Bold(true),
		LogWarn:      lipgloss.NewStyle().Foreground(ColorLogWarn).Bold(true),
		LogInfo:      lipgloss.NewStyle().Foreground(ColorLogInfo),
		LogDebug:     lipgloss.NewStyle().Foreground(ColorLogDebug),
		LogGutter:    lipgloss.NewStyle().Foreground(ColorMuted).Width(6).Align(lipgloss.Right),
		LogSearchHit: lipgloss.NewStyle().Foreground(ColorSearchFg).Background(ColorSearchBg).Bold(true),
		LogCursor:    lipgloss.NewStyle().Foreground(ColorCursorFg).Background(ColorCursorBg).Bold(true),

		ActivePane: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorActiveBorder).
			Padding(0, 1),

		InactivePane: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorMuted).
			Padding(0, 1),
	}
}
