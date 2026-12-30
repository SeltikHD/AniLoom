package tui

import "charm.land/lipgloss/v2"

func renderWelcomeTitle(width int, dark bool) string {
	tone := lipgloss.LightDark(dark)
	mark := lipgloss.NewStyle().Foreground(tone(lipgloss.Color("#075E5E"), lipgloss.Color("#67DBCC")))
	name := lipgloss.NewStyle().Bold(true)
	title := mark.Render("[") + " " + name.Render("AniLoom") + " " + mark.Render("]")
	if width < lipgloss.Width("Your anime. Your sources. Your terminal.") {
		return title
	}
	return title + "\nYour anime. Your sources. Your terminal."
}
