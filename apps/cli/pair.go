package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"time"
)

func openBrowser(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", address)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func (c *client) pair(ctx context.Context, out io.Writer, browser bool) (string, error) {
	var grant struct {
		DeviceCode string `json:"deviceCode"`
		UserCode   string `json:"userCode"`
		ExpiresIn  int    `json:"expiresIn"`
		Interval   int    `json:"interval"`
	}
	if err := c.sendContext(ctx, http.MethodPost, "/api/auth/cli/start", struct{}{}, &grant); err != nil {
		var failure *apiError
		if errors.As(err, &failure) && failure.Status == http.StatusNotFound {
			return "", errors.New("this server does not support pairing; use `melody auth login --method password`")
		}
		return "", err
	}
	if grant.DeviceCode == "" || grant.UserCode == "" || grant.Interval < 1 || grant.Interval >= grant.ExpiresIn || grant.ExpiresIn > 3600 {
		return "", errors.New("invalid pairing response")
	}
	ttl := time.Duration(grant.ExpiresIn) * time.Second
	ctx, cancel := context.WithTimeout(ctx, ttl)
	defer cancel()
	address := c.server + "/login?cli=1"
	if _, err := fmt.Fprintf(out, "\nOpen %s\nEnter this code: %s\n\nWaiting for approval (expires in %s, Ctrl+C to cancel)…\n", cleanText(address), cleanText(grant.UserCode), ttl); err != nil {
		return "", err
	}
	if browser {
		if err := openBrowser(address); err != nil {
			fmt.Fprintln(out, "Could not open a browser. Use the link above on any device.")
		}
	}
	interval := time.Duration(grant.Interval) * time.Second
	payload := map[string]string{"deviceCode": grant.DeviceCode}
	expired := errors.New("code expired; run `melody auth login` again")
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", expired
			}
			return "", ctx.Err()
		case <-time.After(interval):
		}
		var result struct {
			Status string `json:"status"`
			Token  string `json:"token"`
		}
		if err := c.sendContext(ctx, http.MethodPost, "/api/auth/cli/poll", payload, &result); err != nil {
			var failure *apiError
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", expired
			}
			if errors.As(err, &failure) {
				switch failure.Status {
				case http.StatusGone:
					return "", expired
				case http.StatusTooManyRequests:
					continue
				}
			}
			return "", err
		}
		switch result.Status {
		case "approved":
			return result.Token, nil
		case "pending":
			continue
		default:
			return "", errors.New("unexpected pairing status")
		}
	}
}
