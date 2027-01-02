package main

import (
	"image"
	"slices"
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
		if a.mode == askConfirm || a.mode == askWithdraw {
			a.mode, a.selected, a.notice = askCompose, nil, ""
		} else {
			a.close()
		}
		return nil
	}
	if a.checking {
		return nil
	}
	if a.scrollKey(key) {
		return nil
	}
	if a.mode == askConsent && a.promptOffset < a.promptEnd && key != "n" {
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
	case "ctrl+n", "ctrl+r":
		a.control(key)
	case "enter":
		if a.selected != nil {
			return m.activateAsk(a.selected)
		}
		return m.sendAsk()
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

func (a *askChat) scrollKey(key string) bool {
	if a.mode == askConsent {
		switch key {
		case "up", "pgup":
			a.scroll(-a.page)
		case "down", "pgdown":
			a.scroll(a.page)
		default:
			return false
		}
		return true
	}
	if a.mode != askCompose && a.mode != askConfirm {
		return false
	}
	end := len(a.rows)
	if a.mode == askConfirm {
		end = a.promptEnd
	}
	switch key {
	case "up":
		a.scroll(-1)
	case "down":
		a.scroll(1)
	case "pgup":
		a.scroll(-a.page)
	case "pgdown":
		a.scroll(a.page)
	case "home":
		a.scroll(-end)
	case "end":
		a.scroll(end)
	default:
		return false
	}
	return true
}

func (m *playerModel) askChoice(key string) tea.Cmd {
	a := &m.ask
	a.focus = ""
	switch a.mode {
	case askUnavailable:
		if key == "enter" {
			return m.checkAsk()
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
				action := *a.selected
				if action.kind == "queue" && !slices.Equal(action.tracks, m.shared.List) {
					a.notice = "The queue changed. Ask again before clearing it."
					a.mode, a.selected = askCompose, nil
					return nil
				}
				a.mode = askApplying
				if action.kind == "library" {
					action.proposal.library.deviceID = m.deviceID
					action.proposal.library.alone = len(m.shared.Devices) == 1 && m.shared.Devices[0] == m.deviceID
				}
				return func() tea.Msg {
					var result askApplied
					switch action.kind {
					case "queue":
						result.err = sharedOrderContext(m.ctx, m.client, "clear", struct{}{}).err
					case "app":
						result.notice, result.err = m.client.applyAskApp(m.ctx, action)
					case "library":
						result.notice, result.err = m.client.applyAskLibrary(m.ctx, action)
					default:
						result.err = m.client.applyAskAction(m.ctx, action)
					}
					return result
				}
			}
			accept := a.mode == askConsent
			if err := m.client.saveAskConsent(a.revision, accept); err != nil {
				a.notice = "Could not save your choice."
				return nil
			}
			if !accept {
				*a = askChat{configured: true}
				return nil
			}
			a.notice, a.submitOnOpen, a.askViewport = "", false, askViewport{}
			return m.askReady()
		}
	}
	return nil
}

var askControls = []struct{ key, shortcut, label, short string }{
	{"ctrl+n", "[Ctrl+N]", "New chat", "New"},
	{"ctrl+r", "[Ctrl+R]", "Withdraw consent", "Withdraw"},
}

func (a *askChat) control(key string) {
	a.focus, a.selected, a.notice = "", nil, ""
	switch key {
	case "ctrl+n":
		a.newConversation()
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
