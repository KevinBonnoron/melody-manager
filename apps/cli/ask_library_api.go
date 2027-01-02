package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

var errAskLibraryAction = errors.New("invalid library action")

func (c *client) applyAskLibrary(ctx context.Context, a askAction) (string, error) {
	if a.kind != "library" || a.proposal == nil || a.proposal.library == nil {
		return "", errAskLibraryAction
	}
	p := a.proposal.library
	for _, id := range a.tracks {
		if !validAskID(id) {
			return "", errAskLibraryAction
		}
	}
	send := func(method, path string, body any, message string) (string, error) {
		if err := c.sendContext(ctx, method, path, body, nil); err != nil {
			return "", err
		}
		return message, nil
	}
	switch a.command {
	case "createPlaylist":
		if strings.TrimSpace(a.title) == "" {
			return "", errAskLibraryAction
		}
		return send(http.MethodPost, "/api/playlists", map[string]any{"name": a.title, "trackIds": a.tracks}, "Playlist created.")
	case "renamePlaylist", "deletePlaylist", "addToPlaylist", "removeFromPlaylist", "moveInPlaylist":
		if !validAskID(p.playlist) || p.owner == "" || p.owner != c.userID {
			return "", errAskLibraryAction
		}
		path := "/api/playlists/" + p.playlist
		switch a.command {
		case "renamePlaylist":
			if strings.TrimSpace(a.title) != "" {
				return send(http.MethodPut, path, map[string]string{"name": a.title}, "Playlist renamed.")
			}
		case "deletePlaylist":
			return send(http.MethodDelete, path, nil, "Playlist deleted.")
		case "addToPlaylist":
			if len(a.tracks) > 0 {
				return send(http.MethodPost, path+"/tracks", map[string][]string{"trackIds": a.tracks}, "Added to playlist.")
			}
		case "removeFromPlaylist", "moveInPlaylist":
			if p.kind != "track" || !validAskID(a.target) {
				return "", errAskLibraryAction
			}
			if a.command == "removeFromPlaylist" {
				return send(http.MethodDelete, path+"/tracks/"+a.target, nil, "Removed from playlist.")
			}
			from, to := slices.Index(p.before, a.target), p.position-1
			if from < 0 || to < 0 || to >= len(p.before) || from == to {
				return "", errAskLibraryAction
			}
			for _, id := range p.before {
				if !validAskID(id) {
					return "", errAskLibraryAction
				}
			}
			return send(http.MethodPut, path+"/tracks/"+a.target, map[string]any{"position": p.position, "expectedTracks": p.before}, "Track moved.")
		}
		return "", errAskLibraryAction
	}
	if !validAskID(a.target) || p.kind != "track" && p.kind != "album" && p.kind != "artist" && p.kind != "playlist" {
		return "", errAskLibraryAction
	}
	switch a.command {
	case "play", "shuffle", "playNext", "addToQueue":
		if len(a.tracks) == 0 {
			return "", errAskLibraryAction
		}
		if a.command == "playNext" || a.command == "addToQueue" {
			at := "end"
			if a.command == "playNext" {
				at = "next"
			}
			return send(http.MethodPost, "/api/player/add", map[string]any{"tracks": a.tracks, "at": at}, "Added to queue.")
		}
		if p.deviceID == "" {
			return "", errors.New("the shared player is not connected yet")
		}
		if !p.alone {
			if event := sharedOrderContext(ctx, c, "devices", map[string][]string{"deviceIds": {p.deviceID}}); event.err != nil {
				return "", event.err
			}
		}
		return send(http.MethodPost, "/api/player/play", map[string]any{"tracks": a.tracks, "shuffle": a.command == "shuffle"}, "Playback requested.")
	case "like", "dislike", "clearRating":
		return c.applyAskRating(ctx, p.kind, a.target, a.command)
	case "share":
		if p.kind == "track" && validAskID(c.userID) {
			token := rand.Text()
			return send(http.MethodPost, "/api/collections/share_links/records", map[string]string{
				"token": token, "createdBy": c.userID, "track": a.target, "expiresAt": "",
			}, c.server+"/api/share/stream/"+token)
		}
	case "delete":
		if p.kind != "playlist" {
			return send(http.MethodDelete, "/api/collections/"+p.kind+"s/records/"+a.target, nil, "Deleted from the library.")
		}
	case "fetchArtwork":
		if p.kind == "artist" || p.kind == "album" {
			return send(http.MethodPost, "/api/artwork/missing", map[string][]string{p.kind + "s": {a.target}}, "Artwork search started.")
		}
	case "merge":
		if (p.kind == "artist" || p.kind == "album") && validAskID(p.into) && p.into != a.target {
			return send(http.MethodPost, "/api/"+p.kind+"s/"+a.target+"/merge", map[string]string{"into": p.into}, "Merge complete.")
		}
	case "check", "download", "resync":
		if p.kind != "album" {
			return "", errAskLibraryAction
		}
		path := "/api/albums/" + a.target + "/" + a.command
		if a.command == "check" {
			var result struct{ Checked, Changed, Lost int }
			if err := c.sendContext(ctx, http.MethodPost, path, struct{}{}, &result); err != nil {
				return "", err
			}
			return fmt.Sprintf("Checked %d files: %d changed, %d lost.", result.Checked, result.Changed, result.Lost), nil
		}
		return send(http.MethodPost, path, struct{}{}, "Album task started.")
	}
	return "", errAskLibraryAction
}

func (c *client) applyAskRating(ctx context.Context, kind, id, action string) (string, error) {
	if !validAskID(c.userID) {
		return "", errNotLoggedIn
	}
	path := "/api/collections/" + kind + "_ratings/records"
	filter := "user = " + filterQuote(c.userID) + " && " + kind + " = " + filterQuote(id)
	var rows page[trackRating]
	if err := c.sendContext(ctx, http.MethodGet, path+"?perPage=1&fields=id,value&filter="+url.QueryEscape(filter), nil, &rows); err != nil {
		return "", err
	}
	var current trackRating
	if len(rows.Items) > 0 {
		current = rows.Items[0]
		if !validAskID(current.ID) {
			return "", errAskLibraryAction
		}
	}
	if action == "clearRating" {
		action = ""
	}
	if current.Value == action {
		return "Rating is already up to date.", nil
	}
	var err error
	switch {
	case current.ID == "":
		err = c.sendContext(ctx, http.MethodPost, path, map[string]string{"user": c.userID, kind: id, "value": action}, nil)
	case action == "":
		err = c.sendContext(ctx, http.MethodDelete, path+"/"+current.ID, nil, nil)
	default:
		err = c.sendContext(ctx, http.MethodPatch, path+"/"+current.ID, map[string]string{"value": action}, nil)
	}
	if err != nil {
		return "", err
	}
	return "Rating updated.", nil
}
