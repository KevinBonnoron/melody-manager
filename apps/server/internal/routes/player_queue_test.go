package routes

import (
	"errors"
	"reflect"
	"testing"
)

func TestQueuedPlaysNextUnlessAskedForTheEnd(t *testing.T) {
	cases := []struct {
		body   queued
		tracks []string
		next   bool
	}{
		{queued{TrackID: "a"}, []string{"a"}, true},
		{queued{Tracks: []string{"a", "b"}, At: "next"}, []string{"a", "b"}, true},
		{queued{Tracks: []string{"a", "b"}, At: "end"}, []string{"a", "b"}, false},
		{queued{TrackID: "a", Tracks: []string{"b"}, At: "end"}, []string{"a", "b"}, false},
	}
	for _, c := range cases {
		tracks, next, err := c.body.parse()
		if err != nil {
			t.Fatalf("%+v: %v", c.body, err)
		}
		if !reflect.DeepEqual(tracks, c.tracks) || next != c.next {
			t.Fatalf("%+v: tracks = %v, next = %v", c.body, tracks, next)
		}
	}
}

func TestQueuedRefusesWhatItCannotPlace(t *testing.T) {
	for _, body := range []queued{{}, {Tracks: []string{"a", ""}}, {Tracks: []string{"a"}, At: "somewhere"}} {
		if _, _, err := body.parse(); !errors.Is(err, errBadBody) {
			t.Fatalf("%+v: err = %v", body, err)
		}
	}
}

func TestWithoutLeavesOutIgnoredTracksAndKeepsTheOrder(t *testing.T) {
	got := without([]string{"a", "b", "c"}, map[string]bool{"b": true})
	if !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatalf("got = %v", got)
	}
}
