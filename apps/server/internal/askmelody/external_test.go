package askmelody

import (
	"context"
	"io"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

type bandcampTransport struct {
	queries []string
}

func (tr *bandcampTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	query := req.URL.Query().Get("q")
	tr.queries = append(tr.queries, query)
	status := http.StatusOK
	if query == "failed" {
		status = http.StatusBadGateway
	}
	const body = `{"results":[
		{"type":"t","name":"Sunset","band_name":"Quartet","url":"https://fixture.bandcamp.com/track/sunset"},
		{"type":"a","name":"Studio","band_name":"Quartet","url":"https://fixture.bandcamp.com/album/studio"}
	]}`
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestExternalSearchUsesOnlyTheListenersConnectedSources(t *testing.T) {
	f := newCatalogFixture(t)
	listener := f.user(t, "listener")
	f.create(t, "connections", map[string]any{"type": "bandcamp", "user": listener, "enabled": true})
	f.track(t, "Sunset", map[string]any{"origin": "https://fixture.bandcamp.com/track/sunset"})

	transport := &bandcampTransport{}
	original := http.DefaultTransport
	http.DefaultTransport = transport
	defer func() { http.DefaultTransport = original }()
	registry := providers.NewRegistry()
	resolve := func(user string, props map[string]any) map[string]any {
		t.Helper()
		proposal := Block{Type: "ExternalSearch", Props: maps.Clone(props)}
		got := External(context.Background(), f.app, registry, user, proposal)
		if !maps.Equal(proposal.Props, props) {
			t.Fatalf("search changed the proposal for the next turn: %v", proposal.Props)
		}
		return got
	}

	got := resolve("other", map[string]any{"query": "jazz", "source": "bandcamp"})
	if got["error"] != "unavailable" || got["results"] != nil {
		t.Fatalf("another listener's connection granted access: %v", got)
	}
	got = resolve(listener, map[string]any{"query": "jazz", "source": "youtube"})
	if got["error"] != "unavailable" || got["results"] != nil {
		t.Fatalf("unavailable targeted search was broadened: %v", got)
	}
	got = resolve("other", map[string]any{"query": "jazz"})
	if !reflect.DeepEqual(got, map[string]any{"query": "jazz", "results": []map[string]any{}}) || len(transport.queries) != 0 {
		t.Fatalf("search without usable connections returned %v, sent %v", got, transport.queries)
	}

	got = resolve(listener, map[string]any{"query": "jazz"})
	want := map[string]any{"query": "jazz", "results": []map[string]any{{
		"type": "track", "provider": "bandcamp", "importable": true, "title": "Sunset", "artist": "Quartet", "duration": 0,
		"origin": "https://fixture.bandcamp.com/track/sunset", "coverUrl": "", "libraryStatus": map[string]any{"isInLibrary": true},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("default search = %v, want %v", got, want)
	}
	got = resolve(listener, map[string]any{"query": "studio", "source": "bandcamp", "kind": "album"})
	want = map[string]any{"query": "studio", "source": "bandcamp", "kind": "album", "results": []map[string]any{{
		"type": "album", "provider": "bandcamp", "importable": true, "name": "Studio", "artist": "Quartet",
		"origin": "https://fixture.bandcamp.com/album/studio", "coverUrl": "", "libraryStatus": map[string]any{"isInLibrary": false},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("album search = %v, want %v", got, want)
	}
	got = resolve(listener, map[string]any{"query": "failed", "source": "bandcamp"})
	if !reflect.DeepEqual(got, map[string]any{"query": "failed", "source": "bandcamp", "error": "error"}) {
		t.Fatalf("failed search = %v", got)
	}
	if !reflect.DeepEqual(transport.queries, []string{"jazz", "studio", "failed"}) {
		t.Fatalf("unexpected provider searches: %v", transport.queries)
	}
}
