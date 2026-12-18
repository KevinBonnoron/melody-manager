package routes

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

func cliTestHandler(t *testing.T, pb core.App) (http.Handler, *cliPairing) {
	t.Helper()
	router, err := apis.NewRouter(pb)
	if err != nil {
		t.Fatal(err)
	}
	se := &core.ServeEvent{App: pb, Router: router}
	bindAuthSessionMiddleware(se)
	pairing := registerCLIPairing(se)
	router.DELETE("/api/sessions/current", signOutCurrentSession).Bind(apis.RequireAuth())
	handler, err := router.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	return handler, pairing
}

func cliRequest(t *testing.T, handler http.Handler, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("pairing response must not be cached")
	}
	return response
}

type cliStartResponse struct {
	DeviceCode string `json:"deviceCode"`
	UserCode   string `json:"userCode"`
	ExpiresIn  int    `json:"expiresIn"`
	Interval   int    `json:"interval"`
}

func cliStart(t *testing.T, handler http.Handler) cliStartResponse {
	t.Helper()
	response := cliRequest(t, handler, "/api/auth/cli/start", "", `{}`)
	if response.Code != http.StatusOK {
		t.Fatalf("start: %d %s", response.Code, response.Body.String())
	}
	var body cliStartResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.DeviceCode) < 43 || len(body.UserCode) != 9 || body.UserCode[4] != '-' || body.ExpiresIn != 300 || body.Interval != 2 {
		t.Fatalf("invalid start response: %+v", body)
	}
	return body
}

func cliPoll(t *testing.T, handler http.Handler, code string) *httptest.ResponseRecorder {
	t.Helper()
	return cliRequest(t, handler, "/api/auth/cli/poll", "", `{"deviceCode":`+strconvQuote(code)+`}`)
}

func cliApprove(t *testing.T, handler http.Handler, token, code string) *httptest.ResponseRecorder {
	t.Helper()
	return cliRequest(t, handler, "/api/auth/cli/approve", token, `{"userCode":`+strconvQuote(code)+`}`)
}

func TestCLIPairingCreatesIndependentSession(t *testing.T) {
	pb, user := sessionTestApp(t)
	handler, _ := cliTestHandler(t, pb)
	web := sessionLogin(t, handler, user.Email(), "1234567890", "browser")
	pair := cliStart(t, handler)
	pending := cliPoll(t, handler, pair.DeviceCode)
	if pending.Code != http.StatusOK || !strings.Contains(pending.Body.String(), `"status":"pending"`) {
		t.Fatalf("pending: %d %s", pending.Code, pending.Body.String())
	}
	approved := cliApprove(t, handler, web, " "+strings.ToLower(strings.ReplaceAll(pair.UserCode, "-", " "))+" ")
	if approved.Code != http.StatusNoContent {
		t.Fatalf("approve: %d %s", approved.Code, approved.Body.String())
	}
	if replay := cliApprove(t, handler, web, pair.UserCode); replay.Code != http.StatusBadRequest {
		t.Fatalf("approval replay: %d", replay.Code)
	}
	response := cliPoll(t, handler, pair.DeviceCode)
	var result struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK || result.Status != "approved" || result.Token == "" || result.Token == web || tokenSessionID(result.Token) == tokenSessionID(web) {
		t.Fatalf("invalid redemption: %d %+v", response.Code, result)
	}
	if replay := cliPoll(t, handler, pair.DeviceCode); replay.Code != http.StatusGone {
		t.Fatalf("redemption replay: %d", replay.Code)
	}
	if out := sessionRequest(t, handler, http.MethodDelete, "/api/sessions/current", web); out.Code != http.StatusNoContent {
		t.Fatalf("web logout: %d %s", out.Code, out.Body.String())
	}
	if out := sessionRequest(t, handler, http.MethodDelete, "/api/sessions/current", result.Token); out.Code != http.StatusNoContent {
		t.Fatalf("CLI session invalid after web logout: %d %s", out.Code, out.Body.String())
	}
}

func TestCLIPairingRejectsInvalidExpiredAndUnauthenticated(t *testing.T) {
	pb, user := sessionTestApp(t)
	handler, pairing := cliTestHandler(t, pb)
	web := sessionLogin(t, handler, user.Email(), "1234567890", "browser")
	pair := cliStart(t, handler)
	if r := cliApprove(t, handler, "", pair.UserCode); r.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", r.Code)
	}
	if r := cliApprove(t, handler, web, "invalid"); r.Code != http.StatusBadRequest {
		t.Fatalf("invalid code: %d", r.Code)
	}
	if r := cliPoll(t, handler, "unknown"); r.Code != http.StatusGone {
		t.Fatalf("unknown device: %d", r.Code)
	}
	pairing.mu.Lock()
	pairing.pending[sha256.Sum256([]byte(pair.DeviceCode))].expires = time.Now().Add(-time.Second)
	pairing.mu.Unlock()
	if r := cliApprove(t, handler, web, pair.UserCode); r.Code != http.StatusBadRequest {
		t.Fatalf("expired approval: %d", r.Code)
	}
	if r := cliPoll(t, handler, pair.DeviceCode); r.Code != http.StatusGone {
		t.Fatalf("expired poll: %d", r.Code)
	}
}

func TestCLIPairingConcurrentApprovalAndRedemption(t *testing.T) {
	pb, user := sessionTestApp(t)
	handler, _ := cliTestHandler(t, pb)
	web := sessionLogin(t, handler, user.Email(), "1234567890", "browser")
	pair := cliStart(t, handler)
	for _, step := range []struct {
		path, token, body string
		success, rejected int
	}{
		{"/api/auth/cli/approve", web, `{"userCode":` + strconvQuote(pair.UserCode) + `}`, http.StatusNoContent, http.StatusBadRequest},
		{"/api/auth/cli/poll", "", `{"deviceCode":` + strconvQuote(pair.DeviceCode) + `}`, http.StatusOK, http.StatusGone},
	} {
		codes := make(chan int, 4)
		start := make(chan struct{})
		for range cap(codes) {
			go func() {
				req := httptest.NewRequest(http.MethodPost, step.path, strings.NewReader(step.body))
				req.Header.Set("Content-Type", "application/json")
				if step.token != "" {
					req.Header.Set("Authorization", "Bearer "+step.token)
				}
				res := httptest.NewRecorder()
				<-start
				handler.ServeHTTP(res, req)
				codes <- res.Code
			}()
		}
		close(start)
		counts := map[int]int{}
		for range cap(codes) {
			counts[<-codes]++
		}
		if counts[step.success] != 1 || counts[step.rejected] != cap(codes)-1 {
			t.Fatalf("%s returned %v", step.path, counts)
		}
	}
}

func TestCLIPairingLimitsStartsWithoutBlockingRedemption(t *testing.T) {
	pb, user := sessionTestApp(t)
	handler, _ := cliTestHandler(t, pb)
	web := sessionLogin(t, handler, user.Email(), "1234567890", "browser")
	pair := cliStart(t, handler)
	for range 9 {
		cliStart(t, handler)
	}
	if r := cliRequest(t, handler, "/api/auth/cli/start", "", `{}`); r.Code != http.StatusTooManyRequests {
		t.Fatalf("too many new codes: got %d", r.Code)
	}
	if r := cliApprove(t, handler, web, pair.UserCode); r.Code != http.StatusNoContent {
		t.Fatalf("approval failed: %d", r.Code)
	}
	if r := cliPoll(t, handler, pair.DeviceCode); r.Code != http.StatusOK {
		t.Fatalf("redemption failed: %d", r.Code)
	}
}

func TestCLIPairingRetriesFailedSessionCreation(t *testing.T) {
	pb, user := sessionTestApp(t)
	handler, _ := cliTestHandler(t, pb)
	web := sessionLogin(t, handler, user.Email(), "1234567890", "browser")
	pair := cliStart(t, handler)
	if r := cliApprove(t, handler, web, pair.UserCode); r.Code != http.StatusNoContent {
		t.Fatalf("approve: %d", r.Code)
	}
	hook := pb.OnRecordCreate(userSessionsCollection)
	id := hook.BindFunc(func(*core.RecordEvent) error { return errors.New("temporary session write failure") })
	if r := cliPoll(t, handler, pair.DeviceCode); r.Code != http.StatusInternalServerError {
		t.Fatalf("failed session write: %d", r.Code)
	}
	hook.Unbind(id)
	if r := cliPoll(t, handler, pair.DeviceCode); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"status":"approved"`) {
		t.Fatalf("retry failed: %d", r.Code)
	}
	if r := cliPoll(t, handler, pair.DeviceCode); r.Code != http.StatusGone {
		t.Fatalf("replayed successful retry: %d", r.Code)
	}
}

func TestCLIPairingRejectsApprovalBeforePasswordChange(t *testing.T) {
	pb, user := sessionTestApp(t)
	handler, _ := cliTestHandler(t, pb)
	web := sessionLogin(t, handler, user.Email(), "1234567890", "browser")
	pair := cliStart(t, handler)
	if r := cliApprove(t, handler, web, pair.UserCode); r.Code != http.StatusNoContent {
		t.Fatalf("approve: %d", r.Code)
	}
	user.SetPassword("new-password-for-session-test")
	if err := pb.Save(user); err != nil {
		t.Fatal(err)
	}
	if r := cliPoll(t, handler, pair.DeviceCode); r.Code != http.StatusGone {
		t.Fatalf("approval survived password change: %d", r.Code)
	}
}

func TestCLIPairingRejectsRevokedApprovingSession(t *testing.T) {
	pb, user := sessionTestApp(t)
	handler, _ := cliTestHandler(t, pb)
	web := sessionLogin(t, handler, user.Email(), "1234567890", "browser")
	pair := cliStart(t, handler)
	if r := cliApprove(t, handler, web, pair.UserCode); r.Code != http.StatusNoContent {
		t.Fatalf("approve: %d", r.Code)
	}
	if r := sessionRequest(t, handler, http.MethodDelete, "/api/sessions/current", web); r.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", r.Code)
	}
	if r := cliPoll(t, handler, pair.DeviceCode); r.Code != http.StatusGone {
		t.Fatalf("revoked approval: %d", r.Code)
	}
}
