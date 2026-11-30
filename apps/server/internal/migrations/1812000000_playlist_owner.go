package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
	"github.com/pocketbase/pocketbase/tools/types"
)

// A playlist made in the app belongs to whoever made it. An imported one mirrors its source the
// way an album does: one record per origin, readable and likeable by every account, owned by none.
//
// An anonymous request resolves @request.auth.id to NULL, which PocketBase compares as equal to an
// empty owner; the explicit check keeps both kinds from going public.
const playlistReadRule = `@request.auth.id != "" && (origin != "" || owner = @request.auth.id)`
const playlistRatingCreateRule = `@request.auth.id != "" && user = @request.auth.id && (playlist.origin != "" || playlist.owner = @request.auth.id)`
const playlistRatingUpdateRule = "user = @request.auth.id && @request.body.playlist:changed = false && @request.body.user:changed = false"

func init() {
	m.Register(addPlaylistOwner, removePlaylistOwner)
}

func addPlaylistOwner(app core.App) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	playlists, err := app.FindCollectionByNameOrId("playlists")
	if err != nil {
		return err
	}
	// The playback migration renamed tracks.sourceUrl to origin but left playlists behind,
	// so the importer's lookup by origin never matched and every re-import made a copy.
	if field := playlists.Fields.GetByName("sourceUrl"); field != nil && playlists.Fields.GetByName("origin") == nil {
		field.SetName("origin")
	}
	playlists.Fields.Add(&core.RelationField{Name: "owner", CollectionId: users.Id, MaxSelect: 1, CascadeDelete: true})
	playlists.Fields = orderFields(playlists.Fields)
	playlists.ListRule = types.Pointer(playlistReadRule)
	playlists.ViewRule = types.Pointer(playlistReadRule)
	if err := app.Save(playlists); err != nil {
		return err
	}

	// Only playlists made in the app get an owner, and each of those was liked by
	// its creator when it was made. Imported playlists stay ownerless.
	if _, err := app.DB().NewQuery(`
		UPDATE playlists SET owner = (
			SELECT user FROM playlist_ratings
			WHERE playlist = playlists.id AND value = 'like'
			ORDER BY created, id LIMIT 1
		)
		WHERE origin = '' AND EXISTS (
			SELECT 1 FROM playlist_ratings
			WHERE playlist = playlists.id AND value = 'like'
		)
	`).Execute(); err != nil {
		return err
	}

	ratings, err := app.FindCollectionByNameOrId("playlist_ratings")
	if err != nil {
		return err
	}
	ratings.CreateRule = types.Pointer(playlistRatingCreateRule)
	ratings.UpdateRule = types.Pointer(playlistRatingUpdateRule)
	return app.Save(ratings)
}

func removePlaylistOwner(app core.App) error {
	ratings, err := app.FindCollectionByNameOrId("playlist_ratings")
	if err != nil {
		return err
	}
	ratings.CreateRule = types.Pointer("user = @request.auth.id")
	ratings.UpdateRule = types.Pointer("user = @request.auth.id")
	if err := app.Save(ratings); err != nil {
		return err
	}
	playlists, err := app.FindCollectionByNameOrId("playlists")
	if err != nil {
		return err
	}
	playlists.ListRule = types.Pointer(`@request.auth.id != ""`)
	playlists.ViewRule = types.Pointer(`@request.auth.id != ""`)
	playlists.Fields.RemoveByName("owner")
	if field := playlists.Fields.GetByName("origin"); field != nil {
		field.SetName("sourceUrl")
	}
	return app.Save(playlists)
}
