package main

import (
	"image"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type askViewport struct {
	rows                               []askLine
	choices                            []mouseButton
	wrapWidth, offset, page, turnStart int
	revealTurn                         bool
}

func (a *askChat) scroll(delta int) {
	if a.mode == askCompose {
		a.selected = nil
		a.offset = max(0, min(a.offset+delta, len(a.rows)-a.page))
	}
}

func (a *askChat) wrap(width int) {
	if a.wrapWidth == width && !a.revealTurn {
		return
	}
	start := 0
	if a.wrapWidth == width {
		start = a.turnStart
	} else {
		a.wrapWidth, a.rows = width, a.rows[:0]
	}
	for i, line := range a.history[start:] {
		if start+i == a.turnStart && a.revealTurn {
			a.offset = len(a.rows)
		}
		if line.action != nil {
			a.rows = append(a.rows, line)
			continue
		}
		for part := range strings.SplitSeq(ansi.Wrap(line.text, width, ""), "\n") {
			a.rows = append(a.rows, askLine{text: part, muted: line.muted})
		}
	}
	a.revealTurn = false
}

func (a *askChat) modal(width, height int, p uiPalette) string {
	w, _, cols, rows := modalDimensions(width, height, 86, 28)
	if height < 16 {
		rows = height
		if w >= 8 {
			rows = max(height-2, 0)
		}
	}
	if cols == 0 || rows == 0 {
		return ""
	}
	a.choices = a.choices[:0]
	title := p.highlight("Ask Melody")
	if !a.checking && a.mode >= askCompose && cols >= 44 {
		access := "off"
		if a.access != "" {
			access = a.access
		}
		title += p.mutedText("   Library: " + access)
	}
	lines := []string{leftRight(title, p.mutedText("ESC CLOSE"), cols)}
	if a.checking {
		lines = append(lines, p.mutedText("Checking availability…"))
	} else if a.mode == askCompose || a.mode == askThinking || a.mode == askWaiting {
		lines = a.conversation(lines, cols, rows, p)
	} else {
		lines = a.prompt(lines, cols, rows, p)
	}
	if len(lines) > rows {
		lines = lines[:rows]
	}
	for i, line := range lines {
		lines[i] = fitLine(line, cols)
	}
	return p.panel(strings.Join(lines, "\n"), w)
}

func (a *askChat) conversation(lines []string, cols, rows int, p uiPalette) []string {
	a.wrap(cols)
	a.page = max(0, rows-3)
	a.offset = max(0, min(a.offset, len(a.rows)-a.page))
	for _, row := range a.rows[a.offset:min(len(a.rows), a.offset+a.page)] {
		text := row.text
		switch {
		case row.action != nil && row.action == a.selected:
			text = p.selection(row.action.label, cols)
		case row.action != nil:
			text = p.highlight("› " + row.action.label)
		case row.muted:
			text = p.mutedText(text)
		}
		lines = append(lines, text)
	}
	if len(a.rows) == 0 && a.page > 0 {
		lines = append(lines, p.mutedText("Discover artists, find music or make a playlist."))
	}
	for len(lines) <= a.page {
		lines = append(lines, "")
	}
	hint := "Enter send"
	if len(a.history) > 0 {
		hint += "   Tab actions   ↑↓ scroll"
	}
	if a.selected != nil {
		hint = "Enter select   Tab next   Type to reply"
	}
	if a.mode == askThinking {
		hint = "Thinking…   Esc cancel"
	}
	if a.notice != "" {
		hint = a.notice
	}
	if rows > 2 {
		lines = append(lines, p.mutedText(hint))
	}
	input := queryLine(a.draft, "▏", cols-2, p)
	if a.draft == "" {
		input = p.mutedText("Ask a question…")
	}
	return append(lines, p.highlight("› ")+input)
}

func (a *askChat) prompt(lines []string, cols, rows int, p uiPalette) []string {
	paragraph := func(text string) {
		lines = append(lines, strings.Split(ansi.Wrap(text, cols, ""), "\n")...)
	}
	var options []string
	switch a.mode {
	case askConsent:
		paragraph("Discover music and create playlists. Your recent messages, the last reply and searchable sources go to the AI service chosen by your administrator. Library access is separate.")
		if a.submitOnOpen && len(lines)+1 < rows {
			lines = append(lines, "Send: "+a.draft)
		}
		options = []string{"y I agree", "n Not now"}
	case askLibrary, askRequested:
		if a.mode == askRequested {
			paragraph("May I search your library for this request?")
		}
		paragraph("The AI receives the match count and up to 12 track titles, artists, albums, genres and years per search. No audio, ratings or listening history.")
		if a.access == "conversation" || a.access == "always" {
			paragraph("Removing access clears this conversation.")
		}
		options = []string{"c This conversation", "a Always on this device", "n No access"}
	case askWithdraw:
		paragraph("Withdraw consent and clear this conversation and library access?")
		options = []string{"y Withdraw", "n Cancel"}
	case askConfirm:
		lines = append(lines, a.selected.label+"?")
		if a.selected.kind == "save" {
			lines = append(lines, a.selected.title)
		}
		options = []string{"y Confirm", "n Cancel"}
	case askApplying:
		paragraph("Working…")
	}
	if a.notice != "" {
		paragraph(a.notice)
	}
	if len(options) > 0 {
		row := ""
		for _, option := range options {
			label := p.highlight("["+option[:1]+"]") + option[1:]
			length := ansi.StringWidth(label)
			if row != "" && ansi.StringWidth(row)+length+2 > cols {
				lines, row = append(lines, row), ""
			}
			if row != "" {
				row += "  "
			}
			x, y := ansi.StringWidth(row), len(lines)
			a.choices = append(a.choices, mouseButton{image.Rect(x, y, x+length, y+1), option[:1]})
			row += label
		}
		lines = append(lines, row)
	}
	return lines
}
