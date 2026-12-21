package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/hook"

	"github.com/KevinBonnoron/melody-manager/api/internal/config"
	"github.com/KevinBonnoron/melody-manager/api/internal/hooks"
)

// fakeIssuer is an OIDC provider whose userinfo answers with claims. A
// non-nil beforeAnswer runs with each request's path before it is answered.
func fakeIssuer(t *testing.T, claims *map[string]any, beforeAnswer func(path string)) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if beforeAnswer != nil {
			beforeAnswer(r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/issuer/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"issuer":                 server.URL + "/issuer/",
				"authorization_endpoint": server.URL + "/authorize",
				"token_endpoint":         server.URL + "/token",
				"userinfo_endpoint":      server.URL + "/userinfo",
				"jwks_uri":               server.URL + "/jwks",
			})
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access", "token_type": "Bearer", "expires_in": 300})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(*claims)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func oidcRequest(t *testing.T, handler http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

func oidcTestHandler(t *testing.T, claims *map[string]any) (*tests.TestApp, http.Handler, *config.Store) {
	t.Helper()
	pb, handler := usersTestHandler(t)
	settings := config.Fallback("")
	hooks.Register(pb, settings)
	issuer := fakeIssuer(t, claims, nil)

	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	body := `{"enabled":true,"displayName":"My SSO","issuer":"` + issuer.URL + `/issuer/","clientId":"melody","clientSecret":"s3cret"}`
	response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, body)
	if response.Code != http.StatusOK {
		t.Fatalf("configuring OIDC: %d %s", response.Code, response.Body.String())
	}
	return pb, handler, settings
}

func oidcSignIn(t *testing.T, handler http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	return oidcRequest(t, handler, http.MethodPost, "/api/collections/users/auth-with-oauth2", "", `{"provider":"oidc","code":"code","codeVerifier":"verifier","redirectURL":"http://localhost/api/oauth2-redirect"}`)
}

func TestOIDCSettingsAreAdminOnlyAndHideTheSecret(t *testing.T) {
	claims := map[string]any{}
	_, handler, _ := oidcTestHandler(t, &claims)

	user := sessionLogin(t, handler, "test2@example.com", "1234567890", "Firefox/1.0")
	if response := oidcRequest(t, handler, http.MethodGet, "/api/auth/oidc", user, ""); response.Code != http.StatusForbidden {
		t.Fatalf("a user read the OIDC settings: %d", response.Code)
	}
	if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", user, `{"enabled":false}`); response.Code != http.StatusForbidden {
		t.Fatalf("a user changed the OIDC settings: %d", response.Code)
	}

	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	response := oidcRequest(t, handler, http.MethodGet, "/api/auth/oidc", admin, "")
	if response.Code != http.StatusOK {
		t.Fatalf("reading the OIDC settings: %d %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "s3cret") {
		t.Fatalf("the client secret was sent back: %s", response.Body.String())
	}
	var got oidcSettings
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.ClientID != "melody" || !got.HasSecret || got.DisplayName != "My SSO" || !strings.HasSuffix(got.Issuer, "/issuer/") {
		t.Fatalf("unexpected settings: %+v", got)
	}

	// Saving again without the secret keeps it.
	body := `{"enabled":true,"displayName":"SSO","issuer":"` + got.Issuer + `","clientId":"melody"}`
	if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, body); response.Code != http.StatusOK {
		t.Fatalf("saving without the secret: %d %s", response.Code, response.Body.String())
	}
	methods := oidcRequest(t, handler, http.MethodGet, "/api/collections/users/auth-methods", "", "")
	if !strings.Contains(methods.Body.String(), `"displayName":"SSO"`) {
		t.Fatalf("the provider is not offered to the sign-in page: %s", methods.Body.String())
	}

	if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, `{"enabled":true,"issuer":"http://127.0.0.1:1/nowhere","clientId":"melody"}`); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "validation_oidc_discovery_failed") {
		t.Fatalf("an unreachable issuer was accepted: %d %s", response.Code, response.Body.String())
	}

	if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, `{"enabled":false}`); response.Code != http.StatusOK {
		t.Fatalf("disabling OIDC: %d %s", response.Code, response.Body.String())
	}
	methods = oidcRequest(t, handler, http.MethodGet, "/api/collections/users/auth-methods", "", "")
	if strings.Contains(methods.Body.String(), `"name":"oidc"`) {
		t.Fatalf("a disabled provider is still offered: %s", methods.Body.String())
	}
}

func TestOIDCSignInCreatesAnAccountOnlyWhenAllowed(t *testing.T) {
	claims := map[string]any{"sub": "ak-1", "email": "new@example.com", "email_verified": true, "name": "New Person"}
	pb, handler, settings := oidcTestHandler(t, &claims)

	if response := oidcSignIn(t, handler); response.Code != http.StatusForbidden {
		t.Fatalf("an account was created with sign-ups closed: %d %s", response.Code, response.Body.String())
	}

	next := settings.Get()
	next.OIDCRegistrationAllowed = true
	if err := settings.Save(next); err != nil {
		t.Fatal(err)
	}

	response := oidcSignIn(t, handler)
	if response.Code != http.StatusOK {
		t.Fatalf("OIDC sign-up: %d %s", response.Code, response.Body.String())
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if tokenSessionID(body.Token) == "" {
		t.Fatal("the OIDC sign-in did not open a session")
	}
	record, err := pb.FindAuthRecordByEmail("users", "new@example.com")
	if err != nil {
		t.Fatalf("the account was not created: %v", err)
	}
	if record.GetString("role") != "user" || !record.Verified() {
		t.Fatalf("unexpected account: role %q, verified %v", record.GetString("role"), record.Verified())
	}
	if response := sessionRequest(t, handler, http.MethodGet, "/api/plugins", body.Token); response.Code != http.StatusOK {
		t.Fatalf("the OIDC session is not accepted: %d", response.Code)
	}
}

func TestOIDCSignInSignsAnExistingAccountInWithSignUpsClosed(t *testing.T) {
	claims := map[string]any{"sub": "ak-2", "email": "test2@example.com", "email_verified": true}
	pb, handler, _ := oidcTestHandler(t, &claims)
	before, _ := pb.CountRecords("users")

	if response := oidcSignIn(t, handler); response.Code != http.StatusOK {
		t.Fatalf("signing an existing account in: %d %s", response.Code, response.Body.String())
	}
	if after, _ := pb.CountRecords("users"); after != before {
		t.Fatalf("an account was created: %d -> %d", before, after)
	}
}

func oidcLinks(t *testing.T, pb *tests.TestApp) int {
	t.Helper()
	users, err := pb.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	links, err := pb.FindAllExternalAuthsByCollection(users)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, link := range links {
		if link.Provider() == "oidc" {
			count++
		}
	}
	return count
}

func TestOIDCLinksAreDroppedWhenTheIssuerGoes(t *testing.T) {
	claims := map[string]any{"sub": "ak-4", "email": "test2@example.com", "email_verified": true}
	pb, handler, _ := oidcTestHandler(t, &claims)
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	save := func(body string) {
		t.Helper()
		if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, body); response.Code != http.StatusOK {
			t.Fatalf("saving %s: %d %s", body, response.Code, response.Body.String())
		}
	}
	signIn := func() {
		t.Helper()
		if response := oidcSignIn(t, handler); response.Code != http.StatusOK {
			t.Fatalf("OIDC sign-in: %d %s", response.Code, response.Body.String())
		}
	}

	signIn()
	if got := oidcLinks(t, pb); got != 1 {
		t.Fatalf("expected the sign-in to link the account, got %d links", got)
	}

	var current oidcSettings
	if err := json.Unmarshal(oidcRequest(t, handler, http.MethodGet, "/api/auth/oidc", admin, "").Body.Bytes(), &current); err != nil {
		t.Fatal(err)
	}
	save(`{"enabled":true,"displayName":"Renamed","issuer":"` + current.Issuer + `","clientId":"melody"}`)
	if got := oidcLinks(t, pb); got != 1 {
		t.Fatalf("saving the same issuer dropped the links: %d", got)
	}

	other := fakeIssuer(t, &claims, nil)
	save(`{"enabled":true,"issuer":"` + other.URL + `/issuer/","clientId":"melody"}`)
	if got := oidcLinks(t, pb); got != 0 {
		t.Fatalf("a new issuer kept %d links of the old one", got)
	}

	signIn()
	save(`{"enabled":false}`)
	if got := oidcLinks(t, pb); got != 0 {
		t.Fatalf("disabling OIDC kept %d links", got)
	}
}

func TestASaveOverlappingAnIssuerChangeStillDropsItsLinks(t *testing.T) {
	claims := map[string]any{"sub": "ak-5", "email": "test2@example.com", "email_verified": true}
	pb, handler, _ := oidcTestHandler(t, &claims)
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")

	replacement := fakeIssuer(t, &claims, nil)
	var armed atomic.Bool
	slow := fakeIssuer(t, &claims, func(path string) {
		if path != "/issuer/.well-known/openid-configuration" || !armed.CompareAndSwap(true, false) {
			return
		}
		// While the slow save waits on discovery, another save moves to the
		// replacement and someone signs in through it.
		if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, `{"enabled":true,"issuer":"`+replacement.URL+`/issuer/","clientId":"melody"}`); response.Code != http.StatusOK {
			t.Errorf("switching issuer: %d %s", response.Code, response.Body.String())
		}
		if response := oidcSignIn(t, handler); response.Code != http.StatusOK {
			t.Errorf("signing in through the replacement: %d %s", response.Code, response.Body.String())
		}
	})
	slowSettings := `{"enabled":true,"issuer":"` + slow.URL + `/issuer/","clientId":"melody"}`
	if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, slowSettings); response.Code != http.StatusOK {
		t.Fatalf("configuring the slow issuer: %d %s", response.Code, response.Body.String())
	}

	armed.Store(true)
	if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, slowSettings); response.Code != http.StatusOK {
		t.Fatalf("saving the slow issuer again: %d %s", response.Code, response.Body.String())
	}
	if got := oidcLinks(t, pb); got != 0 {
		t.Fatalf("the slow save kept %d links made through the replacement issuer", got)
	}
}

func TestASignInBegunBeforeAnIssuerChangeLinksNothing(t *testing.T) {
	claims := map[string]any{"sub": "ak-6", "email": "test2@example.com", "email_verified": true}
	pb, handler, _ := oidcTestHandler(t, &claims)
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")

	replacement := fakeIssuer(t, &claims, nil)
	var armed atomic.Bool
	racing := fakeIssuer(t, &claims, func(path string) {
		if path != "/userinfo" || !armed.CompareAndSwap(true, false) {
			return
		}
		if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, `{"enabled":true,"issuer":"`+replacement.URL+`/issuer/","clientId":"melody"}`); response.Code != http.StatusOK {
			t.Errorf("switching issuer mid sign-in: %d %s", response.Code, response.Body.String())
		}
	})
	if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, `{"enabled":true,"issuer":"`+racing.URL+`/issuer/","clientId":"melody"}`); response.Code != http.StatusOK {
		t.Fatalf("configuring the racing issuer: %d %s", response.Code, response.Body.String())
	}

	armed.Store(true)
	if response := oidcSignIn(t, handler); response.Code != http.StatusBadRequest {
		t.Fatalf("a sign-in through a replaced issuer went through: %d %s", response.Code, response.Body.String())
	}
	if got := oidcLinks(t, pb); got != 0 {
		t.Fatalf("a sign-in through a replaced issuer left %d links", got)
	}
}

func TestASignInWhoseAccountWasPickedUnderAnotherIssuerIsRefused(t *testing.T) {
	claims := map[string]any{"sub": "ak-7", "email": "nobody@example.com", "email_verified": true}
	pb, handler, _ := oidcTestHandler(t, &claims)
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	configure := func(issuer string) {
		if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, `{"enabled":true,"issuer":"`+issuer+`/issuer/","clientId":"melody"}`); response.Code != http.StatusOK {
			t.Errorf("configuring %s: %d %s", issuer, response.Code, response.Body.String())
		}
	}

	otherClaims := map[string]any{"sub": "ak-7", "email": "test2@example.com", "email_verified": true}
	other := fakeIssuer(t, &otherClaims, nil)
	var duringUserinfo, afterAccountPicked atomic.Bool
	var original *httptest.Server
	original = fakeIssuer(t, &claims, func(path string) {
		if path != "/userinfo" || !duringUserinfo.CompareAndSwap(true, false) {
			return
		}
		// The issuer moves on and the same subject signs in there, so the account
		// is picked from that issuer's link...
		configure(other.URL)
		if response := oidcSignIn(t, handler); response.Code != http.StatusOK {
			t.Errorf("signing in through the other issuer: %d %s", response.Code, response.Body.String())
		}
		afterAccountPicked.Store(true)
	})
	// ...then comes back before the sign-in's checks run.
	pb.OnRecordAuthWithOAuth2Request("users").Bind(&hook.Handler[*core.RecordAuthWithOAuth2RequestEvent]{
		Priority: -1,
		Func: func(e *core.RecordAuthWithOAuth2RequestEvent) error {
			if afterAccountPicked.CompareAndSwap(true, false) {
				configure(original.URL)
			}
			return e.Next()
		},
	})
	configure(original.URL)

	duringUserinfo.Store(true)
	if response := oidcSignIn(t, handler); response.Code != http.StatusBadRequest {
		t.Fatalf("a sign-in reached the account linked under another issuer: %d %s", response.Code, response.Body.String())
	}
}

// addFakeGitHub configures a GitHub provider whose user has a primary email
// that is verified or not.
func addFakeGitHub(t *testing.T, pb *tests.TestApp, verified bool) {
	t.Helper()
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access", "token_type": "Bearer", "expires_in": 300})
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "login": "someone"})
		case "/user/emails":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"email": "someone@example.com", "verified": verified, "primary": true}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(github.Close)

	users, err := pb.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	users.OAuth2.Providers = append(users.OAuth2.Providers, core.OAuth2ProviderConfig{Name: "github", ClientId: "gh", ClientSecret: "gh-secret", TokenURL: github.URL + "/token", UserInfoURL: github.URL + "/user"})
	if err := pb.Save(users); err != nil {
		t.Fatal(err)
	}
}

func TestOtherProvidersMayStillSignUpWithASubmittedEmail(t *testing.T) {
	claims := map[string]any{}
	pb, handler, settings := oidcTestHandler(t, &claims)
	next := settings.Get()
	next.RegistrationAllowed = true
	if err := settings.Save(next); err != nil {
		t.Fatal(err)
	}
	addFakeGitHub(t, pb, false)

	response := oidcRequest(t, handler, http.MethodPost, "/api/collections/users/auth-with-oauth2", "", `{"provider":"github","code":"code","codeVerifier":"verifier","redirectURL":"http://localhost/api/oauth2-redirect","createData":{"email":"submitted@example.com"}}`)
	if response.Code != http.StatusOK {
		t.Fatalf("signing up through another provider: %d %s", response.Code, response.Body.String())
	}
	record, err := pb.FindAuthRecordByEmail("users", "submitted@example.com")
	if err != nil {
		t.Fatalf("the account was not created: %v", err)
	}
	if record.Verified() {
		t.Fatal("a submitted email was taken as verified")
	}
}

func TestOIDCRegistrationDoesNotOpenOtherProviders(t *testing.T) {
	claims := map[string]any{}
	pb, handler, settings := oidcTestHandler(t, &claims)
	next := settings.Get()
	next.OIDCRegistrationAllowed = true
	if err := settings.Save(next); err != nil {
		t.Fatal(err)
	}
	addFakeGitHub(t, pb, true)

	response := oidcRequest(t, handler, http.MethodPost, "/api/collections/users/auth-with-oauth2", "", `{"provider":"github","code":"code","codeVerifier":"verifier","redirectURL":"http://localhost/api/oauth2-redirect"}`)
	if response.Code != http.StatusForbidden {
		t.Fatalf("another provider signed someone up through the OIDC exception: %d %s", response.Code, response.Body.String())
	}
	if _, err := pb.FindAuthRecordByEmail("users", "someone@example.com"); err == nil {
		t.Fatal("an account was created through another provider")
	}
}

func TestDisablingOIDCLeavesOtherProvidersAsTheyWere(t *testing.T) {
	claims := map[string]any{}
	pb, handler, _ := oidcTestHandler(t, &claims)

	users, err := pb.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	users.OAuth2.Providers = append(users.OAuth2.Providers, core.OAuth2ProviderConfig{Name: "github", ClientId: "gh", ClientSecret: "gh-secret"})
	users.OAuth2.Enabled = false
	if err := pb.Save(users); err != nil {
		t.Fatal(err)
	}

	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	if response := oidcRequest(t, handler, http.MethodPut, "/api/auth/oidc", admin, `{"enabled":false}`); response.Code != http.StatusOK {
		t.Fatalf("disabling OIDC: %d %s", response.Code, response.Body.String())
	}

	users, err = pb.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if users.OAuth2.Enabled {
		t.Fatal("disabling OIDC turned OAuth2 sign-in on for the remaining providers")
	}
	if _, ok := users.OAuth2.GetProviderConfig("github"); !ok {
		t.Fatal("the other provider was removed")
	}
}

func TestOIDCSignInNamesAnUnverifiedEmail(t *testing.T) {
	claims := map[string]any{"sub": "ak-3", "email": "other@example.com", "email_verified": false}
	_, handler, settings := oidcTestHandler(t, &claims)
	next := settings.Get()
	next.OIDCRegistrationAllowed = true
	if err := settings.Save(next); err != nil {
		t.Fatal(err)
	}

	response := oidcSignIn(t, handler)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), `"code":"validation_email_not_verified"`) {
		t.Fatalf("expected validation_email_not_verified, got %d %s", response.Code, response.Body.String())
	}
}
