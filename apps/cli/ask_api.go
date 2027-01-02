package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	askPath           = "/api/ask-melody"
	askConsentVersion = 2
)

type askStatus struct {
	Configured bool   `json:"configured"`
	Revision   string `json:"revision"`
}

type askRequest struct {
	Client   string `json:"client"`
	Revision string `json:"revision"`
	Prompt   string `json:"prompt"`
	Context  string `json:"context,omitempty"`
}

func (c *client) askStatus(ctx context.Context) (askStatus, error) {
	var status askStatus
	err := c.sendContext(ctx, http.MethodGet, askPath, nil, &status)
	return status, err
}

func (c *client) ask(ctx context.Context, req askRequest) (askResponse, error) {
	turn := *c
	httpClient := *c.http
	// A turn can chain four library searches and a final 45-second completion.
	httpClient.Timeout = 5 * time.Minute
	turn.http = &httpClient
	req.Client = "cli"
	var response askResponse
	if err := turn.sendContext(ctx, http.MethodPost, askPath, req, &response); err != nil {
		return askResponse{}, err
	}
	for i := range response.Blocks {
		b := &response.Blocks[i]
		if b.needsPlaylists() {
			var err error
			response.playlists, err = c.askPlaylists(ctx)
			response.playlistsUnavailable = err != nil
			break
		}
	}
	return response, nil
}

func (c *client) applyAskAction(ctx context.Context, action askAction) error {
	switch action.kind {
	case "save":
		if strings.TrimSpace(action.title) == "" || len(action.tracks) == 0 {
			return errors.New("a playlist needs a title and tracks")
		}
		return c.sendContext(ctx, http.MethodPost, "/api/playlists", map[string]any{
			"name": action.title, "trackIds": action.tracks,
		}, nil)
	case "track", "artist", "album", "playlist":
		if strings.TrimSpace(action.origin) == "" {
			return errors.New("missing import URL")
		}
		return c.sendContext(ctx, http.MethodPost, "/api/"+action.kind+"s/add", map[string]string{"url": action.origin}, nil)
	default:
		return errors.New("unsupported Ask Melody action")
	}
}

type askPermission struct {
	Version  int    `json:"version"`
	Revision string `json:"revision"`
}

func (c *client) askConsentFile() (string, error) {
	if c.server == "" || c.userID == "" {
		return "", errNotLoggedIn
	}
	scope := sha256.Sum256([]byte(c.server + "\x00" + c.userID))
	return fmt.Sprintf("ask-%x.json", scope), nil
}

func (c *client) askConsent(revision string) (bool, error) {
	name, err := c.askConsentFile()
	if err != nil {
		return false, err
	}
	path, err := configPath(name)
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var consent askPermission
	if err := json.Unmarshal(data, &consent); err != nil {
		return false, nil
	}
	return consent.Version == askConsentVersion && revision != "" && consent.Revision == revision, nil
}

func (c *client) saveAskConsent(revision string, accepted bool) error {
	name, err := c.askConsentFile()
	if err != nil {
		return err
	}
	if !accepted {
		path, err := configPath(name)
		if err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if revision == "" {
		return errors.New("missing Ask Melody provider revision")
	}
	return saveConfig(name, askPermission{Version: askConsentVersion, Revision: revision})
}
