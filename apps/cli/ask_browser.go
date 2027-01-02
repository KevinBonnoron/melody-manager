package main

import (
	"errors"
	"net/url"
	"strings"
)

func validAskID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func (c *client) askPage(path string) (string, error) {
	invalid := errors.New("invalid Melody page")
	base, err := url.Parse(c.server)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" || base.User != nil {
		return "", invalid
	}
	page, err := url.ParseRequestURI(path)
	if err != nil || page.IsAbs() || page.Host != "" || strings.ContainsAny(page.Path, `\%`) {
		return "", invalid
	}
	known := false
	for _, route := range askAppPages {
		if route.path == page.Path {
			known = true
			break
		}
	}
	if !known {
		collection, id, _ := strings.Cut(strings.TrimPrefix(page.Path, "/"), "/")
		if (collection != "albums" && collection != "artists" && collection != "playlists") || !validAskID(id) {
			return "", invalid
		}
	}
	base.Path = strings.TrimRight(base.Path, "/") + page.Path
	base.RawQuery = page.RawQuery
	base.Fragment = ""
	return base.String(), nil
}
