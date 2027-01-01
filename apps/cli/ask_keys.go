package main

import (
	"image"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

func (a *askChat) appendText(text string) {
	if a.checking || a.mode != askCompose || text == "" {
		return
	}
	a.notice, a.selected = "", nil
	a.draft += cleanText(text)
}

func (m *playerModel) askKey(msg tea.KeyPressMsg) tea.Cmd {
	a := &m.ask
	key := msg.String()
	if key == "esc" {
		if a.mode == askConfirm || a.mode == askWithdraw || a.mode == askLibrary {
			a.mode, a.selected, a.notice = askCompose, nil, ""
		} else {
			a.close()
		}
		return nil
	}
	if a.checking {
		return nil
	}
	if a.mode != askCompose {
		return m.askChoice(key)
	}
	switch key {
	case "ctrl+n":
		a.newConversation()
	case "ctrl+l":
		a.mode, a.selected, a.notice = askLibrary, nil, ""
	case "ctrl+r":
		a.mode, a.selected, a.notice = askWithdraw, nil, ""
	case "enter":
		if a.selected != nil {
			return m.activateAsk(a.selected)
		}
		return m.sendAsk()
	case "tab", "shift+tab":
		a.selectAction(key == "shift+tab")
	case "up":
		a.scroll(-1)
	case "down":
		a.scroll(1)
	case "pgup":
		a.scroll(-a.page)
	case "pgdown":
		a.scroll(a.page)
	case "home":
		a.scroll(-len(a.rows))
	case "end":
		a.scroll(len(a.rows))
	case "ctrl+u":
		a.draft, a.notice, a.selected = "", "", nil
	case "backspace", "ctrl+h":
		_, n := utf8.DecodeLastRuneInString(a.draft)
		a.draft, a.notice, a.selected = a.draft[:len(a.draft)-n], "", nil
	case "space", " ":
		a.appendText(" ")
	default:
		a.appendText(msg.Text)
	}
	return nil
}

func (m *playerModel) askChoice(key string) tea.Cmd {
	a := &m.ask
	switch a.mode {
	case askUnavailable:
		if key == "enter" {
			return m.checkAsk()
		}
	case askLibrary, askRequested:
		switch key {
		case "c":
			return m.chooseAccess("conversation")
		case "a":
			return m.chooseAccess("always")
		case "n":
			return m.chooseAccess("off")
		}
	case askConsent, askConfirm, askWithdraw:
		switch key {
		case "n":
			return m.askKey(tea.KeyPressMsg{Code: tea.KeyEscape})
		case "y":
			if a.mode == askConfirm {
				a.mode = askApplying
				action := *a.selected
				return func() tea.Msg { return askApplied{m.client.applyAskAction(m.ctx, action)} }
			}
			accept := a.mode == askConsent
			if err := m.client.saveAskConsent(a.revision, accept, false); err != nil {
				a.notice = "Could not save your choice."
				return nil
			}
			if !accept {
				*a = askChat{configured: true}
				return nil
			}
			a.notice = ""
			return m.askReady()
		}
	}
	return nil
}

func (a *askChat) selectAction(backward bool) {
	start, step := a.offset, 1
	if backward {
		start, step = min(len(a.rows), a.offset+a.page)-1, -1
	}
	if a.selected != nil {
		for i, line := range a.rows {
			if line.action == a.selected {
				start = i + step
				break
			}
		}
	}
	for i := start; i >= 0 && i < len(a.rows); i += step {
		if action := a.rows[i].action; action != nil {
			a.selected = action
			a.offset = scrollOffset(a.offset, i, len(a.rows), a.page)
			return
		}
	}
	a.selected = nil
}

func (m *playerModel) askClick(pt image.Point) tea.Cmd {
	a := &m.ask
	if pt.Y == m.height-1 {
		for _, button := range m.mouse.buttons {
			if pt.In(button.area) {
				if name, ok := strings.CutPrefix(button.key, "ctrl+"); ok {
					return m.askKey(tea.KeyPressMsg{Code: rune(name[0]), Mod: tea.ModCtrl})
				}
			}
		}
	}
	if !pt.In(m.mouse.panel) || pt.In(m.mouse.close) {
		return m.askKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	}
	if a.checking {
		return nil
	}
	pt = pt.Sub(m.mouse.panel.Min)
	if m.mouse.panel.Dx() >= 8 {
		pt = pt.Sub(image.Pt(1, 1))
	}
	for _, button := range a.choices {
		if pt.In(button.area) {
			return m.askChoice(button.key)
		}
	}
	if a.mode == askCompose && pt.Y > 0 && pt.Y <= a.page {
		i := a.offset + pt.Y - 1
		if i < len(a.rows) && a.rows[i].action != nil {
			return m.activateAsk(a.rows[i].action)
		}
	}
	return nil
}
