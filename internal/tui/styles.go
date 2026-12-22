package tui

import "charm.land/lipgloss/v2"

// Styles are values: a screen that needs a margin or a width derives its own.
var (
	accentStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true)
	titleStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true)
	warnStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	noticeStyle  = warnStyle.Bold(true)
	loadingStyle = warnStyle.Italic(true)
	errorStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	textStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("7"))
	dimStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	cardStyle    = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("8")).
			Padding(0, 1)
)
