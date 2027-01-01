package main

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

type paletteCommand struct {
	label string
	key   string
	hint  string
}

type commandPalette struct {
	open       bool
	query      string
	selected   int
	offset     int
	helpOffset int
}

func (m *playerModel) openCommands() {
	m.commands = commandPalette{open: true}
}

func (m *playerModel) availableCommands() []paletteCommand {
	commands := make([]paletteCommand, 0, 14+len(palettes))
	if m.library != nil {
		commands = append(commands, paletteCommand{"Search library", "/", "/ · Ctrl+K"})
		if len(m.filtered) > 0 {
			label := "Open selection"
			if m.selectedTrack() != nil {
				label = "Play selected track"
			}
			commands = append(commands, paletteCommand{label, "enter", "enter"}, paletteCommand{"Switch album / track focus", "tab", "tab"})
		}
		if m.selectedTrack() != nil {
			commands = append(commands, paletteCommand{"Toggle like", "f", "f"}, paletteCommand{"Toggle dislike", "d", "d"})
		}
	}
	if m.ask.configured {
		commands = append(commands, paletteCommand{"Ask Melody", "a", "a"})
	}
	if m.shared.Track != "" {
		label := "Resume playback"
		if m.shared.Playing {
			label = "Pause playback"
		}
		commands = append(commands,
			paletteCommand{label, "space", "space"},
			paletteCommand{"Next track", "n", "n"},
			paletteCommand{"Previous track", "p", "p"},
			paletteCommand{"Seek backward 5 seconds", ",", ","},
			paletteCommand{"Seek forward 5 seconds", ".", "."},
			paletteCommand{"Stop playback / leave session", "s", "s"},
		)
	}
	commands = append(commands,
		paletteCommand{"Cycle repeat mode", "r", "r"},
		paletteCommand{"Keyboard shortcuts", "?", "?"},
		paletteCommand{"Theme: Terminal", "theme:terminal", ""},
		paletteCommand{"Theme: Melody Violet", "theme:melody-violet", ""},
		paletteCommand{"Theme: Melody Fuchsia", "theme:melody-fuchsia", ""},
		paletteCommand{"Theme: Melody Rose", "theme:melody-rose", ""},
		paletteCommand{"Theme: Melody Orange", "theme:melody-orange", ""},
		paletteCommand{"Theme: Melody Amber", "theme:melody-amber", ""},
		paletteCommand{"Theme: Melody Lime", "theme:melody-lime", ""},
		paletteCommand{"Theme: Melody Emerald", "theme:melody-emerald", ""},
		paletteCommand{"Theme: Melody Cyan", "theme:melody-cyan", ""},
		paletteCommand{"Theme: Melody Sky", "theme:melody-sky", ""},
		paletteCommand{"Theme: Catppuccin", "theme:catppuccin", ""},
		paletteCommand{"Theme: Tokyo Night", "theme:tokyo-night", ""},
		paletteCommand{"Theme: Gruvbox", "theme:gruvbox", ""},
		paletteCommand{"Quit", "q", "q"},
	)
	return commands
}

func fuzzyScore(text, query string) (int, bool) {
	text = strings.ToLower(text)
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return 0, true
	}
	if text == query {
		return 10000, true
	}
	if strings.HasPrefix(text, query) {
		return 8000 - len([]rune(text)), true
	}
	if i := strings.Index(text, query); i >= 0 {
		return 6000 - i, true
	}
	needle := []rune(query)
	matched, score, last := 0, 0, -2
	for i, r := range []rune(text) {
		if matched >= len(needle) {
			break
		}
		if r != needle[matched] {
			continue
		}
		score += 10
		if i == last+1 {
			score += 8
		}
		if i == 0 {
			score += 12
		}
		last = i
		matched++
	}
	return score - last, matched == len(needle)
}

func (m *playerModel) filteredCommands() []paletteCommand {
	if _, ok := askCommand(m.commands.query); ok {
		return []paletteCommand{{"Ask Melody", "a", "enter"}}
	}
	commands := m.availableCommands()
	if strings.TrimSpace(m.commands.query) == "" {
		return commands
	}
	type ranked struct {
		command paletteCommand
		score   int
	}
	matches := make([]ranked, 0, len(commands))
	for _, command := range commands {
		score, ok := fuzzyScore(command.label, m.commands.query)
		if !ok {
			continue
		}
		matches = append(matches, ranked{command, score})
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	result := make([]paletteCommand, len(matches))
	for i := range matches {
		result[i] = matches[i].command
	}
	return result
}

func modalDimensions(width, height, maxWidth, maxHeight int) (int, int, int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0, 0, 0
	}
	w, h := min(width, maxWidth), min(height, maxHeight)
	if width >= 24 {
		w = min(w, width-4)
	}
	if height >= 8 {
		h = min(h, height-4)
	}
	innerW, innerH := w, h
	if w >= 8 {
		innerW -= 2
		innerH -= 2
	}
	return w, h, max(innerW, 0), max(innerH, 0)
}

func commandPageSize(width, height int) int {
	_, _, _, h := modalDimensions(width, height, 68, 18)
	return max(h-2, 1)
}

func (c *commandPalette) appendText(text string) {
	if text != "" && strings.IndexFunc(text, unicode.IsControl) < 0 {
		c.query += text
		c.selected, c.offset = 0, 0
	}
}

func (m *playerModel) commandKey(msg tea.KeyPressMsg) tea.Cmd {
	commands := m.filteredCommands()
	count := len(commands)
	page := commandPageSize(m.width, m.height)
	switch msg.String() {
	case "esc":
		m.commands.open = false
	case "up":
		if count > 0 {
			m.commands.selected = (m.commands.selected - 1 + count) % count
		}
	case "down":
		if count > 0 {
			m.commands.selected = (m.commands.selected + 1) % count
		}
	case "pgup":
		m.commands.selected = max(0, m.commands.selected-page)
	case "pgdown":
		m.commands.selected = max(0, min(count-1, m.commands.selected+page))
	case "home":
		m.commands.selected = 0
	case "end":
		m.commands.selected = max(0, count-1)
	case "enter":
		if m.commands.selected >= 0 && m.commands.selected < count {
			m.commands.open = false
			if question, ok := askCommand(m.commands.query); ok {
				return m.openAsk(question)
			}
			return m.action(commands[m.commands.selected].key)
		}
	case "backspace", "ctrl+h":
		if m.commands.query != "" {
			_, n := utf8.DecodeLastRuneInString(m.commands.query)
			m.commands.query = m.commands.query[:len(m.commands.query)-n]
			m.commands.selected, m.commands.offset = 0, 0
		}
	case "ctrl+u":
		m.commands.query = ""
		m.commands.selected, m.commands.offset = 0, 0
	default:
		m.commands.appendText(msg.Text)
	}
	return nil
}

func (m *playerModel) commandModal(width, height int, p uiPalette, commands []paletteCommand) string {
	w, _, innerW, innerH := modalDimensions(width, height, 68, 18)
	if innerW == 0 || innerH == 0 {
		return ""
	}
	lines := make([]string, 0, innerH)
	lines = append(lines, leftRight(p.foreground(p.text).Bold(true).Render("Commands"), p.foreground(p.muted).Render("ESC CLOSE"), innerW))
	if innerH > 1 {
		input := p.highlight("› ") + queryLine(m.commands.query, "▏", innerW-2, p)
		if m.commands.query == "" {
			input = p.highlight("› ▏") + p.mutedText("Type a command…")
		}
		lines = append(lines, fitLine(input, innerW))
	}
	rows := innerH - len(lines)
	if rows > 0 {
		m.commands.offset = scrollOffset(m.commands.offset, m.commands.selected, len(commands), rows)
		if len(commands) == 0 {
			lines = append(lines, fitLine(p.foreground(p.muted).Render("No matching commands"), innerW))
		} else {
			for i := m.commands.offset; i < len(commands) && i < m.commands.offset+rows; i++ {
				command := commands[i]
				hint := command.hint
				if theme, ok := strings.CutPrefix(command.key, "theme:"); ok {
					switch {
					case theme == m.theme:
						hint = "active"
					case i == m.commands.selected:
						hint = "preview"
					}
					if p.accent != nil && innerW >= 32 {
						hint += "  " + p.foreground(palettes[theme].accent).Render("●")
					}
				}
				row := leftRight(command.label, p.mutedText(hint), innerW-2)
				if i == m.commands.selected {
					row = p.selection(row, innerW)
				} else {
					row = fitLine("  "+row, innerW)
				}
				lines = append(lines, row)
			}
		}
	}
	return p.panel(strings.Join(lines, "\n"), w)
}

type shortcut struct{ key, description string }

var shortcuts = []shortcut{
	{": or Ctrl+P", "Command palette"},
	{"a / :ask", "Ask Melody when configured"},
	{"↑ ↓ / j k", "Move selection"},
	{"Tab", "Switch album / track focus"},
	{"Enter / →", "Open selection or play track"},
	{"Click", "Select track; double-click to play"},
	{"Esc / ←", "Back or close panel"},
	{"/ or Ctrl+K", "Search library"},
	{"Space", "Pause / resume"},
	{"n / p", "Next / previous; hold to seek"},
	{", / .", "Seek backward / forward; hold to repeat"},
	{"f / d", "Like / dislike track"},
	{"r", "Cycle repeat mode"},
	{"s", "Stop / leave playback"},
	{"?", "Keyboard shortcuts"},
	{"q / Ctrl+C", "Quit"},
}

func helpPageSize(width, height int) int {
	_, _, _, h := modalDimensions(width, height, 68, 18)
	return max(h-1, 1)
}

func (m *playerModel) helpKey(msg tea.KeyPressMsg) {
	page := helpPageSize(m.width, m.height)
	last := max(0, len(shortcuts)-page)
	switch msg.String() {
	case "up", "k":
		m.commands.helpOffset--
	case "down", "j":
		m.commands.helpOffset++
	case "pgup":
		m.commands.helpOffset -= page
	case "pgdown":
		m.commands.helpOffset += page
	case "home":
		m.commands.helpOffset = 0
	case "end":
		m.commands.helpOffset = last
	}
	m.commands.helpOffset = max(0, min(m.commands.helpOffset, last))
}

func (m *playerModel) helpModal(width, height int, p uiPalette) string {
	w, _, innerW, innerH := modalDimensions(width, height, 68, 18)
	if innerW == 0 || innerH == 0 {
		return ""
	}
	lines := []string{leftRight(p.foreground(p.text).Bold(true).Render("Keyboard shortcuts"), p.foreground(p.muted).Render("ESC CLOSE"), innerW)}
	rows := innerH - 1
	m.commands.helpOffset = max(0, min(m.commands.helpOffset, max(0, len(shortcuts)-rows)))
	for i := m.commands.helpOffset; i < len(shortcuts) && i < m.commands.helpOffset+rows; i++ {
		item := shortcuts[i]
		keyWidth := min(13, max(1, innerW/3))
		key := fitLine(p.foreground(p.accent).Render(item.key), keyWidth)
		lines = append(lines, fitLine(key+" "+p.foreground(p.text).Render(item.description), innerW))
	}
	return p.panel(strings.Join(lines, "\n"), w)
}
