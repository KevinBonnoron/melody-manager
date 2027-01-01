package migrations

import "testing"

func TestAskMelodyAnnouncement(t *testing.T) {
	testAnnouncement(t, announceAskMelody, map[string]announcementCase{
		"existing": {nil, announcementPreferences{"seen": {"askMelody": false, "askMelodySettings": false}}},
		"configured": {
			announcementPreferences{"appearance": {"theme": "prism"}, "seen": {"profileThemes": true, "askMelodySettings": true}},
			announcementPreferences{"appearance": {"theme": "prism"}, "seen": {"profileThemes": true, "askMelodySettings": true, "askMelody": false}},
		},
		"opened": {
			announcementPreferences{"seen": {"askMelody": true}},
			announcementPreferences{"seen": {"askMelody": true, "askMelodySettings": false}},
		},
	})
}
