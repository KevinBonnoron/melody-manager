# HTTP API

Everything is under `/api`, on the same origin as the client. There are two
halves to it.

**The collections** are PocketBase's own REST API: tracks, albums, artists,
playlists, users, and the rest, at `/api/collections/{name}/records` with
PocketBase's filtering, sorting, expansion and realtime subscriptions. Its
[own documentation](https://pocketbase.io/docs/api-records/) covers them, and
the [JavaScript SDK](https://pocketbase.io/docs/client-side-integration/) is
what the client uses.

**The endpoints below** are what collections cannot express: streaming,
speakers, importing, search across sources.

## Authenticating

Authenticate against the `users` collection and send the token as a bearer:

```bash
TOKEN=$(curl -s -X POST http://localhost:8090/api/collections/users/auth-with-password \
  -H 'Content-Type: application/json' \
  -d '{"identity":"you@example.com","password":"..."}' | jq -r .token)

curl -H "Authorization: Bearer $TOKEN" http://localhost:8090/api/devices
```

That call is itself unauthenticated, of course: it is how the token is obtained.
Every endpoint on this page requires the header but these, which sit outside the
authenticated group because the caller cannot set one. An `<audio>` element is
handed a URL, and a speaker fetches the URL by itself.

| Endpoint outside the group | What it answers to instead |
|---|---|
| `GET /api/tracks/{id}/stream` | a short-lived token in the query string, minted per track |
| `GET /api/tracks/{id}/peaks` | the same token, for the same track |
| `GET /api/albums/{id}/cover` | nothing: the artwork was already public |
| `GET /api/share/stream/{token}` | the share link's own token |
| `GET /api/config` | anyone, but it answers less: one flag without the header, the whole file with an administrator's |
| `GET /api/health` | nothing: it says only that the server is up |
| `GET /api/version` | nothing: it says only which build is running |

## Audio

### `GET /api/tracks/{id}/stream`

The audio. `?transcode=mp3` converts on the way out; without it the original
format is served. `?token=` carries a stream token when no header can be set.

### `GET /api/stream-token?track={id}`

Mints that token, for one track, valid briefly. Returns `{ token, expiresIn }`.

### `GET /api/tracks/{id}/peaks`

The waveform, as normalised peaks, for drawing the position bar. Reached the same
way as the audio and by the same permission. Audio that cannot be decoded gives
an empty list rather than an error: the waveform is decoration.

Local conversions and waveforms are cached by the installed file's identity,
size and modification time. Replacing a recording, including a chapter recut,
does not reuse the previous audio's results. Unchanged files can reuse their
cached results only while both the file version and the result itself remain
cached. Waveform results are kept for at most 500 recordings and 24 hours, and
converted audio is subject to the audio cache's own limits, both independent of
the file-version registry. A server restart, version-cache eviction or result
expiry can require the work to be done again.

### `GET /api/albums/{id}/cover`

The album artwork at a plain, stable path. Sonos is less tolerant than a browser
of the URL shape PocketBase files uploads under, which is why this exists.

### `GET /api/share/stream/{token}`

Audio behind a share link, for someone with no account. Gone when the link is
revoked or has expired, and the first request that is not a range request counts
as a play.

## Devices

### `GET /api/devices`

Every device the server knows: speakers on the network and browsers signed in,
with what each is playing.

### `POST /api/devices/{id}/volume`

Set the level, 0 to 100. Volume belongs to the device rather than to what is
playing, which is why it is addressed here and everything else is not.

A device the server does not know, or a speaker it cannot use, answers `404`,
and so does a browser whose connection has since gone. The rest is the speaker's
own: `501` when its protocol has no word for what was asked, `409` when it holds
nothing to act on, and `502` when it cannot be reached at all.

## Playback

One record per user says what should be playing, and it exists whether or not
anything is, and whether or not a client is open. Clients draw it and ask for
changes; the server tells the devices. Orders answer with the whole record, so a
client never has to work out what its own order did.

```json
{
  "track": "...", "position": 61.5, "positionAt": "2026-09-20T17:31:02.412Z",
  "beganAt": "2026-09-20T17:30:01.000Z",
  "playing": true, "waiting": false, "devices": ["..."], "list": ["..."], "order": [2, 0, 1],
  "index": 0, "shuffle": true, "repeat": "none", "now": "2026-09-20T17:31:04.118Z"
}
```

`position` is where the playhead was at `positionAt`, not where it is now: a
client works out the rest itself. `now` is the server's own clock, which is what
a client measures its offset against. `list` is the tracks; `order` is the
permutation they are played in and `index` where the playhead sits in it, so
shuffling reorders without losing what was queued.

`waiting` is a run the devices were told to play that none of them has yet
reported making sound for: loading a stream takes seconds. While it is true the
playhead stays at `position`, and a client watching another device shows it as
loading. Every order that starts sound (play, resume, next, previous, skip,
seek, a change of devices) begins by waiting; the first position report of that
run ends it.

### `GET /api/player`

The record, read without changing it.

### `POST /api/player/play`

Start playing. The body is `{"tracks": ["..."]}` and the first of them is the
one to play; a single track is a list of one. The server extends the list as the
playhead advances, so playback does not stop at the end of what was sent.
Tracks the listener ignored and tracks that cannot be played are left out.

An optional `"shuffle"` sets the mode for this list: `true` turns shuffle on and
lets it choose the first track, `false` turns it off and plays the tracks in the
order sent. Left out, the mode stays what it was.

### `POST /api/player/resume` · `pause` · `next` · `previous`

Transport, with no body. They address the record rather than a device, so
pausing means the same thing when the sound is coming out of three places.

### `POST /api/player/skip`

Put the playhead on a track already in the list. `{"trackId": "..."}`.

### `POST /api/player/ended`

A device reporting that it reached the end of what it was given.
`{"trackId": "...", "cycle": 1758389462412}`, where `cycle` is the run it was
told to play, carried in the order it obeyed. Every device playing a track
reaches its end and says so; the run is what tells one report from several.

### `POST /api/player/seek`

Move within the track. `{"position": 61.5}`, in seconds.

### `POST /api/player/position`

A device reports its actual playhead with
`{"trackId": "...", "position": 61.5, "cycle": 1758389462412}`. The cycle is
the run the device is actually playing, from its play, resume or seek order;
it must not be inferred from a newer record while the device is still obeying
an older one. Reports for a different track, a superseded run or paused
playback are ignored. The response is `{"success": true}` even for an ignored
report. A missing or zero cycle is invalid.

A device sends its first report as soon as the sound of a run actually starts,
not at its next periodic one: that report is what ends `waiting` and anchors the
playhead where the device really is.

### `POST /api/player/add` · `remove`

`{"trackId": "..."}`. An added track goes in just after the one playing rather
than at the end.

### `POST /api/player/clear`

Empty the list. What is playing carries on: it outlives the list it came from.

### `POST /api/player/shuffle` · `repeat`

`{"shuffle": true}` and `{"repeat": "none" | "all" | "one"}`. They belong to the
record, so every device shows the same answer and any of them can change it.

### `POST /api/player/devices`

Where the sound comes out: `{"deviceIds": ["..."]}`. One device is the set of
one and several in step is the same set with more in it. Moving playback keeps
the position, so what was playing carries on where it was.

### `POST /api/player/join` · `leave`

Add or remove one device without naming the others. `{"deviceId": "..."}`.

## Library

### `POST /api/search`

Send `query` and `type` (default `track`). Omit `source` to search all
enabled sources connected for the caller. Set `source` to `library` for
a local search or to a provider ID such as `youtube` to search only that
source. An unavailable or unconnected provider returns `403`.

### `POST /api/tracks/add` · `albums` · `artists` · `playlists`

Import a search result into the library, by the kind of thing it is. The body is
`{"url": "..."}`, where the URL is the `origin` the search result carried; which
source it belongs to follows from it. Returns a task, watched through
`/api/tasks`.

### `POST /api/tracks/preview`

Resolve a URL the way an import would, and return what it would add without
adding anything. The body is `{"url": "..."}` and the answer is
`{"tracks": [...]}`. A video cut on its chapters comes back as one entry per
chapter, each carrying the `startTime` and `endTime` it would be cut on, so the
caller can show the track list before importing it.

A failure answers with a `message` naming why, out of `unsupportedUrl`,
`private`, `unavailable`, `signIn`, `membersOnly` and `geoBlocked`, or
`preview failed` when the source gave a reason this server has no name for.
The reason itself is whatever the source wrote and stays in the server log,
where an unnamed one is logged as `preview failed for a reason with no name`.

### `POST /api/local/scan`

Walk the local music directory again. Returns a task; watch it through
`/api/tasks`. Files already known are skipped, and files that went missing are
marked present again if the walk finds them.
If the configured local root is changing and the watcher has not admitted it
yet, the task fails with `local folder configuration is changing, try again`;
retry once the watcher has switched roots. Download-folder configuration changes
also invalidate a scan's folder snapshot before it imports another file.

### `POST /api/library/check`

Verify that what the library claims is still there.

### `POST /api/albums/{id}/download` · `check` · `resync`

Per-album operations: fetch the audio for a remote album, verify it, re-read it
from the source.

Resync reports failed chapter extraction, refused title edits and failed recuts
in the task's `skipped` count, counting each affected track once. Other videos
continue after an extraction failure. The installed cut bounds stay unchanged
until replacement audio is published, including when a known downloaded file is
temporarily missing. A track that leaves the album before publication is skipped
only when its installed cut still differs from the requested one.

### `GET /api/albums/{id}/artwork` · `GET /api/artists/{id}/artwork`

Look artwork up for an album (by its name and first artist) or an artist, from
the Cover Art Archive (through MusicBrainz), Deezer and, for artists, Wikimedia
Commons (through MusicBrainz and Wikidata). Answers `{"candidates": [...]}`,
best match first, except that the album's or artist's own artwork (a video's
thumbnail, a channel's avatar), when it has any, comes before the catalogues'
whatever the scores; each has `source`, `url`, `thumbUrl`, `title`, an optional
`subtitle`, `width` and `height`, and a `score` from 0 to 100. A source that fails
is left out. Administrators only.

### `PUT /api/albums/{id}/cover` · `PUT /api/artists/{id}/cover` · `DELETE`

Set the artwork from an uploaded file (`multipart/form-data`, field `cover`) or
from a URL the server downloads (`{"url": "..."}`); only images up to 10 MB are
accepted, and a failed download is an error. `DELETE` removes the artwork.
Administrators only.

### `POST /api/artwork/missing`

Fill in missing artwork in the background. `{"albums": [...], "artists": [...]}`
limits the run to those records. An empty body, or empty `albums` and `artists`
lists, is a run over the whole library: a caller whose selection is empty must
not send the request. Only
records without artwork are looked at, and a candidate is applied only when it
scores 90 or more. A record nothing was found for is marked (`artworkMissedAt`)
and left out of whole-library runs for seven days; naming it retries it at once.
A record is not marked when a lookup failed (a catalogue, a YouTube thumbnail or
channel request that errored rather than answered no), so the next run tries it
again. A cover set while the lookup ran is never overwritten by it.
Returns a task of type `artwork` whose `count` is the artwork applied and
`skipped` the records left without. New albums and artists found by a local scan
get the same lookup. Administrators only.

### `PATCH /api/albums` · `PATCH /api/artists/{id}`

Edit the parts of an album or an artist that are not free for anyone to change
through the collection API. `PATCH /api/albums` takes `{"ids": [...], "set":
{...}}` and edits every album given; only the keys present in `set` change:
`name`, `artists` (the ordered credits, replaced exactly, the first being the album
artist), `year` (a number, or `null` to clear) and `type`. Renaming an album moves
its folder, under the local root and under each folder of the artists its
downloaded tracks live in. Changing only its first artist moves the local folder
to the new artist's folder; downloaded files stay where they are, under each
track's own first artist. The `file://` origin of every local
track in the album follows a move; if the new name and first artist belong to another album, the
answer is `409` with `{"message", "code": "album_exists", "conflictId"}` and nothing
changes. `PATCH /api/artists/{id}` takes `name` and `bio`; renaming onto the name of
another artist answers `409` with `"code": "artist_exists"` and that artist as
`conflictId`, and a rename moves the artist's folder under every root and rewrites
the origins of its local tracks.

An album's `type` is `single`, `ep`, `album` or `mix`. A video with no chapters
and no source-listed album is imported as a release named after the track:
`single` below 30 minutes, `mix` at 30 minutes or more. A video cut on its
chapters, and a local album, get theirs from how many tracks they hold and how
long they run
(up to three tracks under half an hour is a single, up to six an EP, a lone
track of half an hour or more a mix, anything else an album). The type is worked
out again whenever tracks come or go, until a `type` is sent: that choice is
kept, and sending an empty `type` hands the decision back. An album that is only
one track of a release the source listed has no type.

An imported video keeps its own album identity even when another video by the
same artist has the same title, including chaptered videos. These albums also
have separate download directories; their displayed names stay unchanged.
Chapters are identified by their video and start time, not by their title:
repeated chapter titles remain separate tracks, and reimporting reuses the
existing tracks and the video's album.

On the first start after this upgrade, the server splits eligible legacy
`"<channel> - youtube"` albums into one album per video and backfills release
types. Renamed albums are not split. The one-shot data conversion runs before
serving requests, after schema migrations, so a failed file move does not leave
a rolled-back database pointing at files that have already moved.
Cover fetching shares a five-second deadline across the entire conversion,
including successful downloads. Once that deadline expires, the split still
finishes without waiting for the remaining covers.
If a legacy album's downloaded files cannot be attributed unambiguously, the
whole album is left unsplit, with its tracks, files and ratings still in place.
The server logs the skipped album and completes the one-shot conversion rather
than blocking startup or retrying the ambiguity on every restart.

### `PATCH /api/tracks`

Edit many tracks at once: `{"ids": [...], "set": {...}}`. Only the keys present
in `set` change.

| Key | Effect |
|---|---|
| `title` | A downloaded track's file is renamed after the title (keeping its number prefix), since it is found by title. A local track keeps its file name. |
| `artists` | The ordered artist ids, not empty. A downloaded track's file moves to the new first artist's folder. |
| `album` | `{"albumId": "..."}` for an existing album or `{"name": "..."}` for a new one, credited to `artists` of this edit, or else to the artists of the first track. Downloaded and local files move into the album's folder, and the `file://` origin of a local track follows. |
| `trackNumber`, `discNumber`, `year` | A number, or `null` to clear. |
| `genres` | Genre names; the ones that do not exist are created. `[]` clears them. |

The request is refused, and nothing changes in the database or on disk, if any of
it is invalid, if a file is already where a track would go, or if an album of
that name by that artist already exists. An album left with no track is removed.
Administrators only. Answers `{"success": true, "albumId": "...",
"removedAlbumIds": [...]}`; `albumId` is there only when `album` was set, and
`removedAlbumIds` lists the source albums removed so callers can leave a deleted
album page.

A downloaded file must be identified unambiguously: repeated on-disk titles
or multiple matching files cause the move to be refused before changing album
associations. Regular-file moves never replace an existing destination. On
filesystems without hard links, including FAT/exFAT, the server instead creates
the destination exclusively, copies and flushes the audio, then removes the
source. This requires temporary space for both copies.
File lookup compares the entire title after the track-number prefix, so
`01 - Opening - Theme.m4a` never supplies audio for `Theme`. If only such a
suffix match exists, the move is refused and legacy conversion skips the
affected album; an exact-title file remains usable even when both files exist.

If cleanup or rollback cannot complete, the error retains both the original
failure and the affected paths. Files are not overwritten to force a rollback;
inspect the reported paths before retrying the operation.

### `POST /api/albums/{id}/merge`

Move every track of the album into the album named by `{"into": "..."}`, and
remove it. Its likes carry over to the destination when the destination has none
from the same person. Administrators only.

### `POST /api/artists/{id}/merge`

Make every credit of the artist, on albums and on tracks, a credit of the artist
named by `{"into": "..."}`, and remove it. A credit list keeps its order, the
destination taking the place of the earlier of the two and appearing once. Each
folder of the artist, under every root, moves into the destination's folder
(folders both have are merged; a file both have refuses the merge before
anything moves), and the `file://` origin of every local track follows. The
artist's likes and dislikes carry over where the destination has none from the
same person. Administrators only.

## Playlists

| Method | Path |
|---|---|
| `GET` | `/api/playlists` |
| `GET` | `/api/playlists/{id}` |
| `POST` | `/api/playlists` |
| `PUT` | `/api/playlists/{id}` |
| `DELETE` | `/api/playlists/{id}` |
| `POST` | `/api/playlists/{id}/tracks` |
| `PUT` | `/api/playlists/{id}/tracks/{trackId}` |
| `DELETE` | `/api/playlists/{id}/tracks/{trackId}` |

To move a track in a manual playlist, send its one-based `position` and
`expectedTracks`, the ordered list of track IDs you reviewed. If that list
has changed, the server returns `409` without modifying the playlist.

## The rest

### `GET /api/config` · `PATCH /api/config`

The operator settings. Anyone gets `registrationAllowed`; an administrator gets
the whole file, and the path it was read from. A `PATCH` carrying part of it
changes only what it carries.

### `GET /api/auth/oidc` · `PUT /api/auth/oidc`

The OIDC sign-in settings: `enabled`, `displayName`, `issuer`, `clientId`, and
`hasSecret` in place of the secret, which is never sent back. A `PUT` with
`enabled` reads the issuer's discovery document before saving, and answers `400`
when it cannot, with `data.issuer.code` set to `validation_oidc_discovery_failed`,
or `validation_required` under each missing field; a `clientSecret` left out
keeps the stored one. `enabled: false` removes the provider.
Administrators only. The sign-in itself is PocketBase's own OAuth2 flow, under the
provider name `oidc`.

### `GET /api/config/address-candidates`

The addresses this server actually has on the network, for setting `publicUrl`
without guessing. Administrators only.

### `GET /api/plugins`

The source manifests, each saying what it can do and whether it is missing
configuration.

### `GET /api/ask-melody/settings` · `PUT /api/ask-melody/settings` · `DELETE /api/ask-melody/settings`

Administrators only. `GET` returns `enabled`, `baseUrl`, `model` and `hasKey`,
never the API key. If saved, `nativeTools` indicates the connection's tool mode.
`PUT` with only `enabled` pauses or resumes the saved
service without removing its key. To configure a service, include `baseUrl`,
`model` and an optional `apiKey` alongside `enabled`. Omit the key to keep it
at the same endpoint, or send an empty string to clear it. A different endpoint
never inherits a key. `DELETE` removes the settings and key from Melody
Manager and returns `204`. Changes take effect immediately.

### `POST /api/ask-melody/settings/openrouter`

Administrators only. After checking the returned OAuth state, send the one-time
`code`, the PKCE `codeVerifier` (S256) and the `revision` read from
`GET /api/ask-melody` before sign-in. A changed revision returns `409`.
The server exchanges the code with OpenRouter and selects `openrouter/auto`.
A paused service remains paused. Returns the same fields as `GET /api/ask-melody/settings`,
never the key. An unsuccessful exchange leaves the previous settings in place.

### `POST /api/ask-melody/settings/models` · `POST /api/ask-melody/settings/test`

Administrators only. Send `enabled: true`, `baseUrl` and an optional `apiKey`
with the same key handling as `PUT`. `models` calls the provider's `GET /models`
and returns `models`, an array of model IDs. `test` also requires `model` and
checks a fixed Chat Completions prompt and a synthetic function call without
accessing the catalog. It returns `{"success":true,"nativeTools":true}` for
a successful round trip, `nativeTools: false` for a compatible JSON-only
response, or `502` on provider failure. Pass the returned `nativeTools` in
`PUT` to save this choice for the tested connection. Neither operation saves
changes or resets consent.

### `GET /api/ask-melody` · `POST /api/ask-melody`

For signed-in listeners. `GET` returns only `configured` and an opaque
`revision` without contacting the provider. With the listener's agreement,
send that `revision` and one `prompt` of up to 1,000 characters. For a follow-up,
include the opaque `context` from the last successful response. Keep it in memory
only. The server sends at most five prompts from this conversation and the
previous model reply, never the resolved cards. Omit `context` to start over.

Before the first `POST`, obtain consent to share both conversation data and
matching track details with the configured AI service, which may be external.
Ask again if the `revision` changes. Discard the context on withdrawal.
The model can request up to four searches per turn, receiving the match count
and up to 12 catalog entries per search. Show each lookup from the optional
`activity` array (`{search, total}`) alongside the answer.

The final response has one to four `blocks` of type `Text`, `Artists`,
`Albums`, `Tracks`, `ExternalSearch`, `Stats`, `Playlist`, `Player`, `Theme`,
`LibraryAction` or `AppAction`, with their `props`.
The server returns text first. Music cards include `results` with a `name`
and an `id` for matches in the library. `Tracks` and `Playlist` share the
filters `track`, `album`, `artists`, `genres`, `fromYear`, `toYear`, `liked`,
`minutes`, `limit` and `order` (`recent`, `popular`, `leastPlayed`, `forgotten`, `shuffle`).
`popular` and `leastPlayed` rank tracks the listener has played by descending
and ascending play count, respectively. `forgotten` sorts by last play date.
Each play-count `Tracks` result includes `plays`. When a single result is
requested and several tracks share that rank, `tied` gives the total number
of tied tracks, including the displayed one. If additional filters rule out every play on a
requested album, `albumOnly: true` identifies the alternative ranking for
the same album without those filters. Label this alternative explicitly.
The server applies these filters locally; it never sends the selection or
play counts to the model.
Playlist cards include `trackIds` and
may offer `fallbackTrackIds` if the filters match nothing. Never start playback
or save a playlist without an explicit user action. A `Stats` card contains a
`summary` with totals and named rankings for the signed-in listener.
An `ExternalSearch` includes `results` from compatible connected sources or
an `error` (`unavailable` or `error`). A targeted search never falls back to
other sources. Each result includes `importable`, the source's ability to
import that type. Do not repeat searches when displaying history or import
results without the listener's approval.
Set the required `client` field to `cli` for the terminal or `web` for the web player.
A `Player` block proposes an `action` such as `like`, `pause` or `next`.
`seekTo` takes a time in seconds in `value`; web players also support
`volume` with a percentage. Playback controls follow the live player and queue.
For ratings, keep the track that was playing when the listener asked.
Require the listener to choose the action. Never send the current track or ratings to the model.
A `Theme` block can propose `theme`, `mode` and `accent` or show a chooser
with empty `props`. Apply a preference only when the listener selects it.
`LibraryAction` targets a track, album, artist or playlist, for example
`{"action":"addToQueue","target":{"kind":"track","name":"Stella Magica"}}`.
`AppAction` opens an application control or proposes a preference such as
`{"action":"coverSize","value":"large"}`. Resolve names in the signed-in
client. Use the existing permissions and confirmations, including for
administrator-only actions. Neither block reports a completed operation.

Chat and connection tests share a limit of one active request per account
and four per server. Each account can start with 40 requests and recovers
one every 15 seconds, up to 40. `429` means the server or provider is busy.
Keep the last successful context and wait at least `Retry-After` seconds
when present. Do not retry automatically.
`410` means the context is no longer valid. Start a new conversation.
`409` means the provider or model changed: ask again before sending anything.
`503` means no provider is configured; `502` means it could not produce a
valid answer. See [Ask Melody](./configuration.md#ask-melody).

### `GET /api/stats/overview`

Plays, listening time, top tracks, artists, albums and genres.

### `DELETE /api/sessions/current` · `DELETE /api/sessions/{id}`

`current` terminates the session identified by the caller's bearer token during
ordinary sign-out. The id form revokes another session individually. Revoking
the current session through that second form is refused; the ordinary sign-out
action owns that operation. The `user_sessions` collection is readable in
realtime by its owner, which keeps the security screen updated.

### `POST /api/events`

A server-sent event stream: playback, devices, tasks. A `POST` rather than a
`GET` so it can carry the bearer header like everything else, and so the client
can declare itself in the body, which is how it shows up as a device to other
sessions.

### `GET /api/tasks` · `DELETE /api/tasks/completed`

Long-running work such as scans, imports and downloads, with their progress.

### `GET /api/health`

`200` once the server is up, PocketBase's own. The Docker image uses it as its
healthcheck.

### `GET /api/version`

Which build is running: the tag it was made from, or the commit in the short
form the image carries, and when it was linked. `task docker-image` stamps a
hand-built one the same way, marking a working copy that had been edited; a
build that was told nothing and cannot work it out says `unknown`. Asked
without a token, so that a deployment can be confirmed from wherever it was
made.
