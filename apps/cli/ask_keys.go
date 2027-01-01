package main

import (
	"image"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

func (a *askChat) appendText(text string) {
	if a.checking || a.mode != askCompose || text == "" {
		return
	}
	a.notice, a.selected, a.focus = "", nil, ""
	a.draft += cleanText(text)
}

func (m *playerModel) askKey(msg tea.KeyPressMsg) tea.Cmd {
	a := &m.ask
	key := msg.String()
	switch key {
	case "ctrl+m", "ctrl+j", "kpenter":
		key = "enter"
	case "ctrl+i":
		key = "tab"
	}
	if key == "esc" {
		a.focus = ""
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
	if key == "tab" || key == "shift+tab" || key == "right" || key == "left" {
		a.moveFocus(key == "shift+tab" || key == "left")
		return nil
	}
	if key == "enter" && a.focus != "" {
		key = a.focus
	}
	if a.mode != askCompose {
		return m.askChoice(key)
	}
	a.focus = ""
	switch key {
	case "ctrl+n", "ctrl+l", "ctrl+r":
		a.control(key)
	case "enter":
		if a.selected != nil {
			return m.activateAsk(a.selected)
		}
		return m.sendAsk()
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
	a.focus = ""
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
				if a.selected.command == "quit" {
					return m.quit()
				}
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
			a.notice, a.submitOnOpen = "", false
			return m.askReady()
		}
	}
	return nil
}

var askControls = []struct{ key, shortcut, label, short string }{
	{"ctrl+l", "[Ctrl+L]", "Library access", "Library"},
	{"ctrl+n", "[Ctrl+N]", "New chat", "New"},
	{"ctrl+r", "[Ctrl+R]", "Withdraw consent", "Withdraw"},
}

func (a *askChat) control(key string) {
	a.focus, a.selected, a.notice = "", nil, ""
	switch key {
	case "ctrl+n":
		a.newConversation()
	case "ctrl+l":
		a.mode = askLibrary
	case "ctrl+r":
		a.mode = askWithdraw
	}
}

func (a *askChat) moveFocus(backward bool) {
	step := 1
	if backward {
		step = -1
	}
	if a.mode != askCompose {
		options := a.options()
		if len(options) == 0 {
			return
		}
		index := -1
		if backward {
			index = 0
		}
		for i, option := range options {
			if option[:1] == a.focus {
				index = i
				break
			}
		}
		a.focus = options[(index+step+len(options))%len(options)][:1]
		return
	}

	index := -1
	if backward {
		index = len(a.buttons) + len(askControls)
	}
	if a.focus != "" {
		for i, control := range askControls {
			if control.key == a.focus {
				index = len(a.buttons) + i
				break
			}
		}
	} else if a.selected != nil {
		for i, button := range a.buttons {
			if button.action == a.selected {
				index = i
				break
			}
		}
	} else if !backward {
		for i, button := range a.buttons {
			if button.area.Min.Y < a.offset {
				index = i
				continue
			}
			if button.area.Min.Y >= a.turnRow && a.turnRow < a.offset+a.page {
				index = i - 1
				break
			}
		}
	}
	a.focus, a.selected, a.notice = "", nil, ""
	index += step
	if index >= 0 && index < len(a.buttons) {
		button := a.buttons[index]
		a.selected = button.action
		a.offset = scrollOffset(a.offset, button.area.Min.Y, len(a.rows), a.page)
	} else if control := index - len(a.buttons); control >= 0 && control < len(askControls) {
		a.focus = askControls[control].key
	}
}

func (m *playerModel) askClick(pt image.Point) tea.Cmd {
	a := &m.ask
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
			if a.mode == askCompose {
				a.control(button.key)
				return nil
			}
			return m.askChoice(button.key)
		}
	}
	if a.mode == askCompose && pt.Y > 0 && pt.Y <= a.page {
		pt.Y += a.offset - 1
		for _, button := range a.buttons {
			if pt.In(button.area) {
				return m.activateAsk(button.action)
			}
		}
	}
	return nil
}
