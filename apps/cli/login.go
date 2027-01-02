package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

const loginUsage = "melody auth login [--method browser|code|password] [server]"

const authUsage = `  ` + loginUsage + `
  melody auth status          Check the session and show the account and server
  melody auth logout          Revoke the session and sign out

Login methods:
  browser    Open the approval page in your browser
  code       Show a code to approve on another device
  password   Enter email and password in this terminal
`

func runAuth(ctx context.Context, args []string, input io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprint(out, "Usage:\n", authUsage)
		return err
	}
	if args[0] == "login" {
		return login(ctx, input, out, args[1:])
	}
	if args[0] != "logout" && args[0] != "status" {
		return fmt.Errorf("unknown auth command %q; run melody auth --help", args[0])
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		_, err := fmt.Fprintln(out, "Usage: melody auth", args[0])
		return err
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: melody auth %s", args[0])
	}
	if args[0] == "logout" {
		return logout(ctx, out)
	}
	c, account, err := authenticatedClient(ctx)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Signed in as %s on %s\n", cleanText(account), cleanText(c.server))
	return err
}

func authenticatedClient(ctx context.Context) (*client, string, error) {
	session, err := loadSession()
	if err != nil {
		return nil, "", err
	}
	c := newClient(session)
	if c.userID == "" {
		return nil, "", errNotLoggedIn
	}
	var user struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	path := "/api/collections/users/records/" + url.PathEscape(c.userID) + "?fields=id,name,email"
	if err := c.sendContext(ctx, http.MethodGet, path, nil, &user); err != nil {
		var failure *apiError
		if errors.As(err, &failure) && (failure.Status == http.StatusUnauthorized || failure.Status == http.StatusForbidden || failure.Status == http.StatusNotFound) {
			return nil, "", errNotLoggedIn
		}
		return nil, "", fmt.Errorf("checking session: %w", err)
	}
	if user.ID != c.userID {
		return nil, "", errNotLoggedIn
	}
	return c, cmp.Or(user.Email, user.Name, user.ID), nil
}

func login(ctx context.Context, input io.Reader, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("login", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var method string
	flags.StringVar(&method, "method", "", "browser, code or password")
	if len(args) > 1 && !strings.HasPrefix(args[0], "-") {
		args = append(args[1:], args[0])
	}
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		_, err := fmt.Fprint(out, "Usage:\n", authUsage)
		return err
	} else if err != nil || flags.NArg() > 1 || (method != "" && method != "browser" && method != "code" && method != "password") {
		return errors.New("usage: " + loginUsage)
	}
	in := bufio.NewReader(input)
	server := strings.TrimSpace(flags.Arg(0))
	if flags.NArg() == 0 {
		var err error
		server, err = promptLine(in, out, "Server URL: ")
		if err != nil {
			return err
		}
	}

	u, err := url.Parse(server)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errors.New("invalid server URL: use an http or https URL without credentials, query, or fragment")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return errors.New("invalid server URL port")
		}
	}
	c := newClient(&Session{Server: server})
	terminal, _ := input.(*os.File)
	if terminal != nil && !term.IsTerminal(int(terminal.Fd())) {
		terminal = nil
	}
	if method == "" {
		if terminal == nil {
			method = "password"
		} else {
			method, err = chooseLoginMethod(in, out)
			if err != nil {
				return err
			}
		}
	}
	var token string
	switch method {
	case "browser", "code":
		token, err = c.pair(ctx, out, method == "browser")
	case "password":
		token, err = c.passwordLogin(ctx, in, out, terminal)
	}
	if err != nil {
		return fmt.Errorf("login failed: %w", err)
	}
	if token == "" {
		return errors.New("login failed: server returned an empty token")
	}
	if err := saveSession(&Session{Server: c.server, Token: token}); err != nil {
		return fmt.Errorf("saving session: %w", err)
	}
	_, err = fmt.Fprintln(out, "Signed in.")
	return err
}

func chooseLoginMethod(in *bufio.Reader, out io.Writer) (string, error) {
	fmt.Fprintln(out, "Sign in to Melody Manager\n\n  1  Open this computer's browser\n  2  Use a code on another device\n  3  Enter email and password here")
	for {
		choice, err := promptLine(in, out, "\nChoose a method [1]: ")
		if err != nil {
			return "", err
		}
		switch strings.ToLower(choice) {
		case "", "1", "browser":
			return "browser", nil
		case "2", "code":
			return "code", nil
		case "3", "password":
			return "password", nil
		}
		fmt.Fprintln(out, "Enter 1, 2 or 3.")
	}
}

func (c *client) passwordLogin(ctx context.Context, in *bufio.Reader, out io.Writer, terminal *os.File) (string, error) {
	email, err := promptLine(in, out, "Email: ")
	if err != nil {
		return "", err
	}
	if _, err := fmt.Fprint(out, "Password: "); err != nil {
		return "", err
	}
	var password string
	if terminal != nil {
		secret, readErr := term.ReadPassword(int(terminal.Fd()))
		fmt.Fprintln(out)
		if readErr != nil {
			return "", readErr
		}
		password = string(secret)
	} else {
		password, err = readLine(in)
		if err != nil {
			return "", err
		}
	}

	var response struct {
		Token string `json:"token"`
	}
	err = c.sendContext(ctx, http.MethodPost, "/api/collections/users/auth-with-password", map[string]string{
		"identity": email,
		"password": password,
	}, &response)
	return response.Token, err
}

func promptLine(in *bufio.Reader, out io.Writer, prompt string) (string, error) {
	if _, err := fmt.Fprint(out, prompt); err != nil {
		return "", err
	}
	value, err := readLine(in)
	return strings.TrimSpace(value), err
}

func readLine(in *bufio.Reader) (string, error) {
	value, err := in.ReadString('\n')
	if err != nil && (err != io.EOF || value == "") {
		return "", err
	}
	return strings.TrimSuffix(strings.TrimSuffix(value, "\n"), "\r"), nil
}

func logout(ctx context.Context, out io.Writer) error {
	session, err := loadSession()
	if err == nil {
		err = newClient(session).signOut(ctx)
	} else {
		err = removeSession()
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Signed out.")
	return err
}

func (c *client) signOut(ctx context.Context) error {
	if err := c.sendContext(ctx, http.MethodDelete, "/api/sessions/current", nil, nil); err != nil {
		return fmt.Errorf("server sign-out failed: %w", err)
	}
	// A second terminal may have signed in since this player started.
	session, err := loadSession()
	if errors.Is(err, errNotLoggedIn) {
		return nil
	}
	if err != nil {
		return err
	}
	if session.Token != c.token || strings.TrimRight(session.Server, "/") != c.server {
		return nil
	}
	return removeSession()
}

func removeSession() error {
	path, err := configPath(sessionFile)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
