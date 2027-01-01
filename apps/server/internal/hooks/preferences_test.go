package hooks

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

func parsePreferenceRequest(t *testing.T, data string) (preferences, error) {
	t.Helper()
	e := &core.RequestEvent{}
	e.Request = httptest.NewRequest("PATCH", "/", strings.NewReader(data))
	e.Request.Header.Set("Content-Type", "application/json")
	e.Request.Body = &router.RereadableReadCloser{ReadCloser: e.Request.Body}
	t.Cleanup(func() { e.Request.Body.Close() })
	info, err := e.RequestInfo()
	if err != nil {
		t.Fatal(err)
	}
	return readPreferencePatch(e, info)
}

func TestRejectInvalidPreferences(t *testing.T) {
	for _, value := range []string{
		`null`, `false`, `[]`, `"{}"`,
		`{"unknown":{}}`, `{"playback":null}`, `{"library":[]}`, `{"appearance":"dark"}`,
		`{"appearance":{"mode":"dark","role":"admin"}}`, `{"appearance":{"theme":"dark"}}`,
		`{"regional":{"language":null}}`, `{"regional":{"dateFormat":"us"}}`,
		`{"playback":{"progressCursor":"off"}}`, `{"playback":{"progressCursor":0}}`,
		`{"library":{"showMetadata":"false"}}`, `{"library":{"defaultTab":["all"]}}`,
		`{"seen":{"profileThemes":0}}`, `{"seen":{"profileThemes":"true"}}`,
		`{"seen":{"askMelody":"false"}}`, `{"seen":{"askMelodySettings":1}}`,
	} {
		if _, err := parsePreferenceRequest(t, `{"preferences":`+value+`}`); err == nil {
			t.Errorf("accepted preferences %s", value)
		}
	}
}

func TestMergePreferences(t *testing.T) {
	users := core.NewAuthCollection("users")
	users.Fields.Add(&core.JSONField{Name: "preferences"})
	user := core.NewRecord(users)
	for _, data := range []string{
		`{"preferences":{"appearance":{"mode":"dark"},"playback":{"progressCursor":true,"progressShape":"wave"}}}`,
		`{"preferences":{"appearance":{"theme":"vinyl"},"playback":{"progressCursor":false},"library":{"showMetadata":false}}}`,
		`{"preferences":{"appearance":{},"regional":{"language":"browser"}}}`,
		`{"preferences":{"seen":{"askMelody":false,"askMelodySettings":false}}}`,
		`{"preferences":{"seen":{"askMelodySettings":true}}}`,
		`{"name":"new name"}`,
	} {
		patch, err := parsePreferenceRequest(t, data)
		if err != nil {
			t.Fatal(err)
		}
		if err := mergePreferences(user, patch); err != nil {
			t.Fatal(err)
		}
	}
	var got preferences
	if err := user.UnmarshalJSONField("preferences", &got); err != nil {
		t.Fatal(err)
	}
	want := preferences{
		"appearance": {"mode": "dark", "theme": "vinyl"},
		"playback":   {"progressCursor": false, "progressShape": "wave"},
		"library":    {"showMetadata": false},
		"regional":   {"language": "browser"},
		"seen":       {"askMelody": false, "askMelodySettings": true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("merged preferences = %#v, want %#v", got, want)
	}
}
