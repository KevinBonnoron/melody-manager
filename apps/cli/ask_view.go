package main

import (
	"image"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type askButton struct {
	area   image.Rectangle
	action *askAction
}

type askViewport struct {
	buttons                                              []askButton
	rows                                                 []askLine
	choices                                              []mouseButton
	promptOffset, promptEnd                              int
	wrapWidth, wrapped, offset, page, turnStart, turnRow int
	revealTurn                                           bool
}

func (a *askChat) scroll(delta int) {
	switch a.mode {
	case askCompose:
		a.selected, a.focus = nil, ""
		a.offset = max(0, min(a.offset+delta, len(a.rows)-a.page))
	case askConsent, askConfirm:
		a.promptOffset = max(0, min(a.promptOffset+delta, a.promptEnd))
	}
}

func (a *askChat) wrap(width int) {
	if a.wrapWidth != width {
		a.wrapWidth, a.rows, a.wrapped = width, a.rows[:0], 0
		a.buttons = a.buttons[:0]
	}
	for i, line := range a.history[a.wrapped:] {
		if line.user && len(a.rows) > 0 {
			a.rows = append(a.rows, askLine{})
		}
		if a.wrapped+i == a.turnStart {
			a.turnRow = len(a.rows)
		}
		if len(line.actions) != 0 {
			a.wrapActions(line.actions, width)
		} else if line.compact {
			a.rows = append(a.rows, line)
		} else {
			for part := range strings.SplitSeq(ansi.Wrap(line.text, width, ""), "\n") {
				a.rows = append(a.rows, askLine{text: part, muted: line.muted})
			}
		}
	}
	if a.revealTurn {
		a.offset = a.turnRow
	}
	a.wrapped, a.revealTurn = len(a.history), false
}

func (a *askChat) wrapActions(actions []askAction, width int) {
	start, x := 0, 0
	for i := range actions {
		action := &actions[i]
		length := ansi.StringWidth(action.label) + 4
		if x > 0 && x+length > width {
			a.rows = append(a.rows, askLine{actions: actions[start:i]})
			start, x = i, 0
		}
		y := len(a.rows)
		if !action.done {
			a.buttons = append(a.buttons, askButton{image.Rect(x, y, x+length, y+1), action})
		}
		x += length + 2
	}
	a.rows = append(a.rows, askLine{actions: actions[start:]})
	if list := actions[len(actions)-1].list; list != nil {
		rows := list.rows
		if !list.expanded {
			rows = rows[:askPreviewSize]
		}
		a.rows = append(a.rows, rows...)
	}
}

func (a *askChat) actionBar(actions []askAction, p uiPalette) string {
	var bar strings.Builder
	for i := range actions {
		if i != 0 {
			bar.WriteString("  ")
		}
		action := &actions[i]
		switch {
		case action.done:
			bar.WriteString(p.mutedText("  " + action.label + "  "))
		case action == a.selected:
			bar.WriteString(p.selection(action.label, ansi.StringWidth(action.label)+4))
		default:
			bar.WriteString(p.highlight("[ " + action.label + " ]"))
		}
	}
	return bar.String()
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
	chat := a.mode == askCompose || a.mode == askThinking || a.mode == askWaiting
	margin := ""
	if !a.checking && !chat && cols >= 72 && rows >= 11 {
		margin = "  "
	}
	lines := []string{leftRight(margin+title, p.mutedText("ESC CLOSE"), cols)}
	if a.checking {
		lines = append(lines, p.mutedText("Checking availability…"))
	} else if chat {
		lines = a.conversation(lines, cols, rows, p)
	} else {
		lines = a.prompt(lines, margin, cols-2*len(margin), rows, p)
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
	showControls := a.mode == askCompose && rows >= 5
	spacious := showControls && rows >= 10
	a.page = max(0, rows-3)
	if showControls {
		a.page--
	}
	if spacious {
		a.page -= 2
	}
	a.offset = max(0, min(a.offset, len(a.rows)-a.page))
	for _, row := range a.rows[a.offset:min(len(a.rows), a.offset+a.page)] {
		text := row.text
		switch {
		case len(row.actions) > 0:
			text = a.actionBar(row.actions, p)
		case row.heading:
			text = leftRight(p.highlight(row.text), p.highlight(row.detail), cols)
		case row.compact:
			text = leftRight(row.text, p.mutedText(row.detail), cols)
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
	hint := "Enter send   Tab navigate"
	if len(a.buttons) > 0 && a.draft == "" {
		hint = "Tab select action"
		if cols >= 44 {
			hint += "   Type to reply"
		}
	}
	if a.selected != nil || a.focus != "" {
		hint = "Enter select   ←→ navigate"
		if cols >= 44 {
			hint += "   Type to reply"
		}
	}
	if len(a.rows) > a.page && cols >= ansi.StringWidth(hint)+12 {
		hint += "   ↑↓ scroll"
	}
	if a.mode == askThinking {
		hint = "Thinking…   Esc cancel"
	}
	if a.notice != "" {
		hint = a.notice
	}
	if a.request == nil {
		if spacious {
			lines = append(lines, p.rule(cols))
		}
		cursor := "▏"
		if a.focus != "" || a.selected != nil {
			cursor = ""
		}
		input := queryLine(a.draft, cursor, cols-2, p)
		if a.draft == "" {
			input = p.mutedText("Ask a question…")
		}
		lines = append(lines, p.highlight("› ")+input)
		if spacious {
			lines = append(lines, "")
		}
		if showControls {
			lines = append(lines, a.controlBar(cols, len(lines), p))
		}
	}
	if rows > 2 {
		lines = append(lines, p.mutedText(hint))
	}
	return lines
}

func (a *askChat) controlBar(cols, y int, p uiPalette) string {
	var bar strings.Builder
	x := 0
	for _, control := range askControls {
		selected := a.focus == control.key
		if cols < 17 && a.focus != "" && !selected {
			continue
		}
		label := control.label
		if cols < 48 {
			label = control.short
		}
		shortcut := ""
		if cols >= 36 {
			shortcut = control.shortcut + " "
		}
		if x > 0 {
			bar.WriteString("  ")
			x += 2
		}
		end := x + 2 + ansi.StringWidth(shortcut) + ansi.StringWidth(label)
		if selected {
			bar.WriteString(p.selection(shortcut+label, end-x))
		} else {
			bar.WriteString("  ")
			if shortcut != "" {
				bar.WriteString(p.highlight(shortcut))
			}
			bar.WriteString(label)
		}
		a.choices = append(a.choices, mouseButton{image.Rect(x, y, end, y+1), control.key})
		x = end
	}
	return bar.String()
}

func (a *askChat) options() []string {
	switch a.mode {
	case askConsent:
		return []string{"y I agree", "n Not now"}
	case askWithdraw:
		return []string{"y Withdraw", "n Cancel"}
	case askConfirm:
		return []string{"y Confirm", "n Cancel"}
	}
	return nil
}

func (a *askChat) prompt(lines []string, margin string, cols, rows int, p uiPalette) []string {
	var body []string
	paragraph := func(text string) {
		for line := range strings.SplitSeq(ansi.Wrap(text, cols, ""), "\n") {
			body = append(body, margin+line)
		}
	}
	switch a.mode {
	case askConsent:
		paragraph("The AI service chosen by your administrator may be external. It receives your recent messages, the last reply and searchable sources.")
		paragraph("The AI can search your library. Each read-only search shares the match count and metadata for up to 12 matching tracks (title, artist, album, genre and year). No audio, ratings or listening history.")
		paragraph("Your choice is saved on this device. You can withdraw consent at any time.")
		if a.submitOnOpen && len(body)+2 < rows {
			body = append(body, margin+"Question: "+a.draft)
		}
	case askWithdraw:
		paragraph("Withdraw consent on this device and clear this conversation?")
	case askConfirm:
		paragraph(a.selected.label + "?")
		if a.selected.kind == "save" {
			paragraph(a.selected.title)
		}
	case askApplying:
		paragraph("Working…")
	}
	if a.notice != "" {
		paragraph(a.notice)
	}
	var choices []string
	x := 0
	for _, option := range a.options() {
		key := option[:1]
		label := p.highlight("[" + key + "]")
		if cols >= 12 && (rows >= 4 || cols >= 25) {
			label += option[1:]
		}
		length := ansi.StringWidth(label) + 1
		if x == 0 || x+length > cols {
			choices = append(choices, margin)
			x = 0
		} else {
			choices[len(choices)-1] += "  "
		}
		y := len(choices) - 1
		marker := " "
		if a.focus == key {
			marker = p.highlight("▌")
		}
		choices[y] += marker + label
		a.choices = append(a.choices, mouseButton{image.Rect(x, y, x+length, y+1), key})
		x += length + 2
	}

	if a.mode == askConsent || a.mode == askConfirm {
		if rows <= len(lines)+len(choices) {
			lines = lines[:0]
		}
		a.page = max(0, rows-len(lines)-len(choices))
		if a.mode == askConfirm && len(body) > a.page && a.page > 1 {
			a.page--
		}
		a.promptEnd = max(0, len(body)-a.page)
		a.promptOffset = min(a.promptOffset, a.promptEnd)
		body = body[a.promptOffset:min(len(body), a.promptOffset+a.page)]
		if a.mode == askConsent && a.promptOffset < a.promptEnd {
			a.choices = a.choices[:0]
			lines = append(lines, body...)
			return append(lines, margin+p.mutedText("↓ More"))
		}
	}
	spare := rows - len(lines) - len(body) - len(choices)
	if spare >= 3 {
		lines = append(lines, "")
	}
	lines = append(lines, body...)
	if len(choices) == 0 {
		return lines
	}
	if spare >= 2 {
		lines = append(lines, "")
	}
	for i := range a.choices {
		a.choices[i].area = a.choices[i].area.Add(image.Pt(len(margin), len(lines)))
	}
	lines = append(lines, choices...)
	if spare >= 4 {
		lines = append(lines, "")
	}
	if spare >= 1 {
		hint := "Tab choose   Enter confirm"
		if a.mode == askConfirm && a.promptEnd > 0 {
			hint = "↑↓ scroll"
		}
		lines = append(lines, margin+p.mutedText(hint))
	}
	return lines
}
