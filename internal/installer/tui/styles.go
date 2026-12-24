package tui

import "github.com/charmbracelet/lipgloss"

var (
	colorBlue    = lipgloss.Color("12")
	colorGreen   = lipgloss.Color("10")
	colorRed     = lipgloss.Color("9")
	colorYellow  = lipgloss.Color("11")
	colorGray    = lipgloss.Color("8")
	colorWhite   = lipgloss.Color("15")
	colorMagenta = lipgloss.Color("13")

	styleTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorMagenta).
			MarginBottom(1)

	styleSection = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorBlue)

	styleDone = lipgloss.NewStyle().
			Foreground(colorGreen)

	styleFailed = lipgloss.NewStyle().
			Foreground(colorRed)

	styleSkipped = lipgloss.NewStyle().
			Foreground(colorYellow)

	stylePending = lipgloss.NewStyle().
			Foreground(colorGray)

	styleDetail = lipgloss.NewStyle().
			Foreground(colorGray).
			PaddingLeft(4)

	styleHint = lipgloss.NewStyle().
			Foreground(colorYellow).
			PaddingLeft(4)

	styleBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBlue).
			Padding(1, 2)

	styleKey = lipgloss.NewStyle().
			Foreground(colorGray)
)

const (
	iconDone    = "✓"
	iconFailed  = "✗"
	iconRunning = "→"
	iconPending = "·"
	iconSkipped = "–"
)
