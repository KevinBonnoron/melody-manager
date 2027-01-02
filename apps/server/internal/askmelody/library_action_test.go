package askmelody

import (
	"encoding/json"
	"testing"
)

func TestLibraryActionPermissionsAndTargets(t *testing.T) {
	for _, tc := range []struct {
		props string
		user  bool
		admin bool
	}{
		{`{"action":"like","target":{"kind":"track","name":"Song","artist":"Band"}}`, true, true},
		{`{"action":"clearRating","target":{"kind":"playlist","name":"Mix"}}`, true, true},
		{`{"action":"addToQueue","target":{"kind":"artist","current":true}}`, true, true},
		{`{"action":"share","target":{"kind":"album","current":true}}`, false, false},
		{`{"action":"play","target":{"kind":"playlist","current":true}}`, false, false},
		{`{"action":"play","target":{"kind":"track","name":"Song","current":true}}`, false, false},
		{`{"action":"play","target":{"kind":"track","name":"Song","id":"untrusted"}}`, false, false},
		{`{"action":"play","target":{"kind":"track","name":"https://invalid.example"}}`, false, false},
		{`{"action":"play","target":{"kind":"track","name":"record000000001"}}`, true, true},
		{`{"action":"play","target":{"kind":"track","name":"congratulations"}}`, true, true},
		{`{"action":"play","target":{"kind":"track","name":"www.example.org"}}`, false, false},
		{`{"action":"play","target":{"kind":"track","name":"spotify:track:abc"}}`, false, false},
		{`{"action":"play","target":{"kind":"track","name":"song\nname"}}`, false, false},
		{`{"action":"createPlaylist"}`, true, true},
		{`{"action":"createPlaylist","name":"Test","target":{"kind":"album","name":"First"}}`, true, true},
		{`{"action":"createPlaylist","name":null}`, false, false},
		{`{"action":"addToPlaylist","playlist":"Road","target":{"kind":"track","current":true}}`, true, true},
		{`{"action":"removeFromPlaylist","playlist":"Road","target":{"kind":"artist","current":true}}`, false, false},
		{`{"action":"moveInPlaylist","playlist":"Road","position":1,"target":{"kind":"track","name":"Song"}}`, true, true},
		{`{"action":"moveInPlaylist","playlist":"Road","position":1.5,"target":{"kind":"track","name":"Song"}}`, false, false},
		{`{"action":"moveInPlaylist","playlist":"Road","position":0,"target":{"kind":"track","name":"Song"}}`, false, false},
		{`{"action":"renamePlaylist","playlist":"Road","name":"  "}`, false, false},
		{`{"action":"deletePlaylist","playlist":"Road","owner":"other"}`, false, false},
		{`{"action":"delete","target":{"kind":"track","current":true}}`, false, true},
		{`{"action":"delete","target":{"kind":"playlist","name":"Mix"}}`, false, false},
		{`{"action":"edit","target":{"kind":"artist","name":"Band"},"metadata":{}}`, false, false},
		{`{"action":"download","target":{"kind":"album","name":"First"}}`, false, true},
		{`{"action":"merge","target":{"kind":"artist","name":"Band"},"other":{"kind":"album","name":"First"}}`, false, false},
		{`{"action":"merge","target":{"kind":"artist","name":"Band"},"other":{"kind":"artist","name":"Group"}}`, false, true},
	} {
		var props map[string]any
		if err := json.Unmarshal([]byte(tc.props), &props); err != nil {
			t.Fatal(err)
		}
		if validLibraryAction(props, false) != tc.user || validLibraryAction(props, true) != tc.admin {
			t.Errorf("unexpected access for %s (want user=%t admin=%t)", tc.props, tc.user, tc.admin)
		}
	}
}
