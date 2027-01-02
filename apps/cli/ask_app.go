package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
)

type askAppProposal struct {
	value any
}

var askAppPages = map[string]struct{ title, path string }{
	"home":          {"Home", "/"},
	"library":       {"Library", "/library"},
	"search":        {"Search", "/search"},
	"history":       {"Listening history", "/history"},
	"stats":         {"Statistics", "/stats"},
	"encore":        {"Encore", "/encore"},
	"profile":       {"Profile", "/profile"},
	"shares":        {"Shares", "/shares"},
	"sources":       {"Sources", "/sources"},
	"devices":       {"Devices", "/devices"},
	"adminUsers":    {"User management", "/admin/users"},
	"adminSettings": {"Admin settings", "/admin/settings"},
}

var askProfileSections = map[string]string{
	"account": "Account", "security": "Security", "appearance": "Appearance",
	"playback": "Playback", "librarySettings": "Library", "region": "Region",
}

var askHistoryPeriods = map[string]string{"all": "All periods", "today": "Today", "week": "Last 7 days", "month": "Last 30 days"}
var askLibraryTabs = []any{"all", "artists", "albums", "tracks", "playlists"}
var askLoudnessTargets = map[string]int{"quiet": -18, "normal": -14, "loud": -11}

var askAppSettings = map[string]struct {
	section, label string
	choices        []any
}{
	"defaultTab":        {"library", "Web library default tab", askLibraryTabs},
	"coverSize":         {"library", "Web cover size", []any{"auto", "small", "medium", "large"}},
	"showMetadata":      {"library", "Web metadata display", []any{true, false}},
	"density":           {"appearance", "Web display density", []any{"auto", "compact", "comfortable"}},
	"language":          {"regional", "Web language", []any{"browser", "en", "fr"}},
	"dateFormat":        {"regional", "Web date format", []any{"auto", "dmy", "mdy", "iso"}},
	"progressShape":     {"playback", "Web progress shape", []any{"auto", "bars", "columns", "wave", "plain"}},
	"progressCursor":    {"playback", "Web progress cursor", []any{true, false}},
	"waveStyle":         {"playback", "Web wave style", []any{"filled", "stroked"}},
	"normalizeLoudness": {"", "account loudness normalization", []any{true, false}},
	"loudnessTarget":    {"", "account loudness target", []any{"quiet", "normal", "loud"}},
}

func (out *askCardLines) appAction(p *askProps) {
	page := p.Action
	var detail, query string
	switch p.Action {
	case "open":
		page = p.Page
		if page == "search" {
			out.action(askAction{kind: "search", label: "Search CLI library"})
		}
	case "quickSearch":
		out.action(askAction{kind: "search", label: "Search CLI library"})
		out.player("commands", 0, askTargets{}, nil)
		page, detail = "search", "Use Ctrl+K in the Web client to import a URL."
	case "library":
		if !slices.Contains(askLibraryTabs, any(p.Tab)) {
			return
		}
		query = "?tab=" + p.Tab
	case "source":
		if p.Tab == "playlists" || !slices.Contains(askLibraryTabs, any(p.Tab)) {
			return
		}
		page, detail = "sources", "Choose a source, then select the "+p.Tab+" tab."
	case "history":
		period, ok := askHistoryPeriods[p.Period]
		if !ok {
			return
		}
		detail = "Choose the period: " + period + "."
	case "encore":
		if p.Year < 1971 || p.Year > 9999 {
			return
		}
		query = "?year=" + strconv.Itoa(p.Year)
	case "account", "security", "appearance", "playback", "librarySettings", "region":
		if p.Action == "appearance" {
			out.action(askAction{kind: "themes", label: "Choose a CLI theme"})
		}
		page, detail = "profile", "In Profile, choose "+askProfileSections[p.Action]+"."
	case "tasks":
		page, detail = "home", "Select the bell to view tasks or clear completed tasks."
	case "toggleSidebar":
		page, detail = "home", "Press Ctrl+B or Cmd+B in the Web client to toggle the sidebar."
	case "shares", "sources", "devices", "adminUsers":
	case "signOut":
		if p.Value == nil {
			out.appChange(p, "Sign out of this CLI session and quit Melody")
		}
		return
	default:
		setting := askAppSettings[p.Action]
		if !slices.Contains(setting.choices, p.Value) {
			return
		}
		choice := fmt.Sprint(p.Value)
		if p.Action == "loudnessTarget" {
			choice += fmt.Sprintf(" (%d LUFS)", askLoudnessTargets[choice])
		} else if enabled, ok := p.Value.(bool); ok {
			choice = "off"
			if enabled {
				choice = "on"
			}
		}
		out.appChange(p, "Set "+setting.label+" to "+choice)
		return
	}
	link, ok := askAppPages[page]
	if !ok {
		return
	}
	if detail != "" {
		out.line(detail, true)
	}
	if p.Action == "library" {
		link.title = askParts(link.title, p.Tab)
	} else if p.Action == "encore" {
		link.title += " " + strconv.Itoa(p.Year)
	}
	out.action(askAction{kind: "browser", target: link.path + query, label: "Open " + link.title + " in browser (Web client)"})
}

func (out *askCardLines) appChange(p *askProps, label string) {
	out.action(askAction{kind: "app", command: p.Action, label: label, proposal: &askProposal{app: &askAppProposal{value: p.Value}}})
}

func (c *client) applyAskApp(ctx context.Context, action askAction) (string, error) {
	if !validAskID(c.userID) || c.token == "" {
		return "", errNotLoggedIn
	}
	if action.kind != "app" || action.proposal == nil || action.proposal.app == nil {
		return "", errors.New("missing app proposal")
	}
	name, value := action.command, action.proposal.app.value
	if name == "signOut" && value == nil {
		if err := c.signOut(ctx); err != nil {
			return "", err
		}
		return "Signed out.", nil
	}
	setting := askAppSettings[name]
	if !slices.Contains(setting.choices, value) {
		return "", errors.New("invalid app preference")
	}
	path := "/api/collections/users/records/" + c.userID
	switch name {
	case "loudnessTarget":
		var account struct {
			NormalizeLoudness bool `json:"normalizeLoudness"`
		}
		if err := c.sendContext(ctx, http.MethodGet, path+"?fields=normalizeLoudness", nil, &account); err != nil {
			return "", err
		}
		if !account.NormalizeLoudness {
			return "", errors.New("enable loudness normalization before changing the target")
		}
		value = askLoudnessTargets[value.(string)]
	case "progressCursor", "waveStyle":
		if err := c.checkAskProgress(ctx, path, name); err != nil {
			return "", err
		}
	}
	patch := map[string]any{name: value}
	message := "Playback preference saved. Applies to the next track in the CLI."
	if setting.section != "" {
		patch = map[string]any{"preferences": map[string]any{setting.section: patch}}
		message = "Web preference saved."
	}
	if err := c.sendContext(ctx, http.MethodPatch, path, patch, nil); err != nil {
		return "", err
	}
	return message, nil
}

func (c *client) checkAskProgress(ctx context.Context, path, name string) error {
	var account struct {
		Preferences struct {
			Appearance struct {
				Theme string `json:"theme"`
			} `json:"appearance"`
			Playback struct {
				ProgressShape string `json:"progressShape"`
			} `json:"playback"`
		} `json:"preferences"`
	}
	if err := c.sendContext(ctx, http.MethodGet, path+"?fields=preferences", nil, &account); err != nil {
		return err
	}
	shape := account.Preferences.Playback.ProgressShape
	if shape == "" || shape == "auto" {
		shape = map[string]string{"melody": "bars", "studio": "columns", "vinyl": "plain", "prism": "wave"}[account.Preferences.Appearance.Theme]
	}
	if name == "waveStyle" && shape != "wave" {
		return errors.New("set the Web progress shape to wave first")
	}
	if name == "progressCursor" && shape == "plain" {
		return errors.New("the plain Web progress bar has no cursor")
	}
	return nil
}
