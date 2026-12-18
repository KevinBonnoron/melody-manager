package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Session is what the client needs between two runs: where the server is, and
// the proof that it may talk to it.
type Session struct {
	Server string `json:"server"`
	Token  string `json:"token"`
}

const (
	sessionFile     = "session.json"
	preferencesFile = "preferences.json"
)

type preferences struct {
	Theme string `json:"theme"`
}

func configPath(name string) (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}

	return filepath.Join(dir, "melody-manager", name), nil
}

func loadPreferences() (preferences, error) {
	path, err := configPath(preferencesFile)
	if err != nil {
		return preferences{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return preferences{}, nil
	}
	if err != nil {
		return preferences{}, err
	}
	var prefs preferences
	if err := json.Unmarshal(data, &prefs); err != nil {
		return preferences{}, err
	}
	return prefs, nil
}

func loadSession() (*Session, error) {
	path, err := configPath(sessionFile)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errNotLoggedIn
	}
	if err != nil {
		return nil, err
	}

	var session Session
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, fmt.Errorf("invalid session file: %w", errNotLoggedIn)
	}
	if session.Token == "" || session.Server == "" {
		return nil, errNotLoggedIn
	}

	return &session, nil
}

func saveSession(session *Session) error {
	return saveConfig(sessionFile, session)
}

func saveConfig(name string, value any) error {
	path, err := configPath(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}

	file, err := os.CreateTemp(filepath.Dir(path), "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

var errNotLoggedIn = errors.New("not signed in: run `melody auth login`")
