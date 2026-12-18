package main

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type uiPalette struct {
	accent, purple, green, yellow color.Color
	text, muted, border, surface  color.Color
}

func melodyPalette(accent, text, muted, border, surface string) uiPalette {
	return uiPalette{
		lipgloss.Color(accent), lipgloss.Color("#ed8dea"), lipgloss.Color("#6adc7b"), lipgloss.Color("#eea444"),
		lipgloss.Color(text), lipgloss.Color(muted), lipgloss.Color(border), lipgloss.Color(surface),
	}
}

var palettes = map[string]uiPalette{
	"terminal": {
		lipgloss.Cyan, lipgloss.Magenta, lipgloss.Green, lipgloss.Yellow,
		lipgloss.NoColor{}, lipgloss.BrightBlack, lipgloss.BrightBlack, nil,
	},
	"melody-violet":  melodyPalette("#b5a3ff", "#f1f0ff", "#a09eb6", "#4a4568", "#232038"),
	"melody-fuchsia": melodyPalette("#ed8dea", "#faedf9", "#ad9aac", "#5c3f5a", "#2f1c2f"),
	"melody-rose":    melodyPalette("#ff8ba0", "#ffedef", "#b5989c", "#663d43", "#361a1f"),
	"melody-orange":  melodyPalette("#f69c73", "#feeee7", "#b49b8f", "#65402f", "#361c11"),
	"melody-amber":   melodyPalette("#eea444", "#fbf0e4", "#af9e8a", "#5f4526", "#322009"),
	"melody-lime":    melodyPalette("#92ca4f", "#edf5e7", "#9aa68f", "#40512e", "#1c2810"),
	"melody-emerald": melodyPalette("#58d097", "#e7f6ed", "#8fa899", "#2c543f", "#0d2a1c"),
	"melody-cyan":    melodyPalette("#3accd4", "#e3f6f7", "#88a8a9", "#1b5457", "#002a2c"),
	"melody-sky":     melodyPalette("#65c0fc", "#e6f4fe", "#8ea4b5", "#2b4f67", "#0c2637"),
	"catppuccin": {
		lipgloss.Color("#89b4fa"), lipgloss.Color("#cba6f7"), lipgloss.Color("#a6e3a1"), lipgloss.Color("#f9e2af"),
		lipgloss.Color("#cdd6f4"), lipgloss.Color("#a6adc8"), lipgloss.Color("#585b70"), lipgloss.Color("#313244"),
	},
	"tokyo-night": {
		lipgloss.Color("#7dcfff"), lipgloss.Color("#bb9af7"), lipgloss.Color("#9ece6a"), lipgloss.Color("#e0af68"),
		lipgloss.Color("#c0caf5"), lipgloss.Color("#909bc3"), lipgloss.Color("#414868"), lipgloss.Color("#24283b"),
	},
	"gruvbox": {
		lipgloss.Color("#fabd2f"), lipgloss.Color("#d3869b"), lipgloss.Color("#b8bb26"), lipgloss.Color("#fe8019"),
		lipgloss.Color("#ebdbb2"), lipgloss.Color("#a89984"), lipgloss.Color("#665c54"), lipgloss.Color("#3c3836"),
	},
}

func newUIPalette() uiPalette {
	return paletteFor("terminal")
}

func paletteFor(name string) uiPalette {
	if !terminalColorEnabled() {
		return uiPalette{}
	}
	if p, ok := palettes[name]; ok {
		return p
	}
	return palettes["terminal"]
}

func (p uiPalette) foreground(c color.Color) lipgloss.Style {
	s := lipgloss.NewStyle()
	if c != nil {
		s = s.Foreground(c)
	}
	return s
}

func (p uiPalette) mutedText(text string) string { return p.foreground(p.muted).Render(text) }

func (p uiPalette) highlight(text string) string {
	return p.foreground(p.accent).Bold(true).Render(text)
}

func (p uiPalette) rule(width int) string {
	return p.foreground(p.border).Render(strings.Repeat("─", width))
}

func (p uiPalette) panel(body string, width int) string {
	if width < 8 {
		return body
	}
	s := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(width)
	if p.accent != nil {
		s = s.BorderForeground(p.accent)
	}
	return s.Render(body)
}

func fitLine(text string, width int) string {
	if width <= 0 {
		return ""
	}
	used := ansi.StringWidth(text)
	if used > width {
		text = ansi.Truncate(text, width, "…")
		used = ansi.StringWidth(text)
	}
	return text + strings.Repeat(" ", width-used)
}

func leftRight(left, right string, width int) string {
	remaining := width - ansi.StringWidth(right)
	if remaining <= 1 || right == "" {
		return fitLine(left, width)
	}
	return fitLine(left, remaining-1) + " " + right
}
