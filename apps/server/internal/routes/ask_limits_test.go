package routes

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAskMelodyCapacityAndRefill(t *testing.T) {
	limits := askLimits{active: make(map[string]bool), fullAt: make(map[string]time.Time)}
	now := time.Now()
	for i := range askConcurrent {
		if limits.acquire(fmt.Sprint(i), now) != 0 {
			t.Fatal("different listeners could not ask concurrently")
		}
	}
	if limits.acquire("other", now) == 0 {
		t.Fatal("exceeded server capacity")
	}
	limits.finish("0")
	for range askBurst {
		if limits.acquire("other", now) != 0 {
			t.Fatal("a rejected request consumed quota")
		}
		limits.finish("other")
	}
	if wait := limits.acquire("other", now.Add(askRefill-time.Millisecond)); wait != time.Millisecond {
		t.Fatalf("expected the last millisecond of backoff, got %v", wait)
	}
	if limits.acquire("other", now.Add(askRefill)) != 0 {
		t.Fatal("listener could not use a replenished request")
	}
	limits.finish("other")
	if limits.acquire("other", now.Add(askRefill)) == 0 {
		t.Fatal("refill restored more than one request")
	}
	if limits.acquire("1", now.Add(time.Hour)) == 0 {
		t.Fatal("an in-flight request lost its slot after a refill")
	}
}

func TestAskMelodySharesCapacityAcrossClientsAndConnectionTests(t *testing.T) {
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
			http.Error(w, "private provider message", http.StatusTooManyRequests)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"type\":\"Text\",\"props\":{\"text\":\"Try jazz.\"}}"}}]}`)
	}))
	defer provider.Close()
	handler, listener := askMelodyHandler(t, provider.URL, "model", "")
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	revision := askRevision(t, handler, admin)
	ask := func(token, client string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"client":%q,"prompt":"Suggest music","revision":%q}`, client, revision)
		req := httptest.NewRequest(http.MethodPost, "/api/ask-melody", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- ask(admin, "web") }()
	select {
	case <-started:
	case rec := <-done:
		t.Fatalf("initial request failed: %s", rec.Body)
	}
	func() {
		defer close(release)
		if rec := ask(admin, "cli"); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "1" || !strings.Contains(rec.Header().Get("Access-Control-Expose-Headers"), "Retry-After") {
			t.Fatalf("second client: %d %v", rec.Code, rec.Header())
		}
		askRequest(t, handler, admin, http.MethodPost, "/api/ask-melody/settings/test", fmt.Sprintf(`{"baseUrl":%q,"enabled":true,"model":"model"}`, provider.URL), http.StatusTooManyRequests)
		if rec := ask(listener, "web"); rec.Code != http.StatusOK || calls.Load() != 2 {
			t.Fatalf("another listener: %d, provider calls: %d", rec.Code, calls.Load())
		}
	}()
	if rec := <-done; rec.Code != http.StatusTooManyRequests || strings.Contains(rec.Body.String(), "private provider message") {
		t.Fatalf("provider overload: %d %s", rec.Code, rec.Body)
	}
	if rec := ask(admin, "cli"); rec.Code != http.StatusOK {
		t.Fatalf("slot was not released after provider error: %d", rec.Code)
	}
}
