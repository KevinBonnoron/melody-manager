# Melody Manager — Go API (embedded PocketBase)

Single Go binary that embeds PocketBase (DB, auth, admin UI, REST, realtime) and
adds the melody-specific endpoints. Replaces the old `server/` (Hono) + `db/`
(PocketBase binary).

## Run

The repo uses [Task](https://taskfile.dev) (provided by the nix dev shell, which
`.envrc`'s `use flake` loads automatically). From the repo root:

```bash
task dev      # Go backend (:8090) + Vite client (:5173), once the backend answers
task api      # backend only, rebuilt and restarted on every Go change
task build    # build the Go binary (bin/melody-api) + client bundle
task --list   # all tasks
```

Migrations apply automatically on boot. First run prints an admin setup URL
(`/_/`); or create a superuser:

```bash
task superuser -- admin@example.com 'your-password'
```

`CGO_ENABLED=0` is set by the Taskfile (PocketBase uses pure-Go
`modernc.org/sqlite`).

- Admin UI: http://127.0.0.1:8090/_/
- REST API: http://127.0.0.1:8090/api/

## Endpoints

PocketBase serves auth, realtime, files and the **collections API** — the client
reads `albums`/`artists`/`tracks`/`playlists` directly via
`/api/collections/{name}/records`, so those need no custom routes.

Custom melody endpoints (under `/api`): `GET /plugins`, `POST /search`,
`POST /{albums,artists,tracks,playlists}/add`, `POST /local/scan`,
`GET /tracks/stream/{id}` (range + `?transcode=mp3|wav|flac|aac`),
`GET /tracks/peaks/{id}`, `GET /stats/overview`, `GET /stats/play-counts`,
`GET /playlists`, `GET /playlists/{id}`, `GET /tasks`,
`DELETE /tasks/completed`, `GET /tasks/events` (SSE), `GET /share/stream/{token}`.

Admins edit metadata with `PATCH /albums`, `PATCH /tracks` and
`PATCH /artists/{id}`. File moves preserve distinct playable local origins and
refuse collisions with recordings used by other tracks. An overlapping file
write returns 503 without changing the edit; retry once that write finishes.

Chapter resync reserves uniquely title-matched chapters before matching overlaps,
preserves manual numbering, and reports unmatched tracks. Changed chapter bounds
recut the verified playing file, including files outside the provider's download
root. A failed record save restores the previous audio, or removes the new output
if there was none. A second resync of the same album is rejected while the first
is running; queued tracks that leave before their recut are reported as skipped.

Downloads publish batches once outstanding source audio and staged cuts reach a
soft 256 MiB threshold. One active source and its current cut can exceed it;
sources are removed as soon as their pending cuts have settled. A folder error
skips the affected track without discarding other valid cuts.
Local scans update availability without overwriting concurrent metadata edits
and retry a temporarily unmeasured duration on the next scan.

## yt-dlp and outbound traffic

yt-dlp resolves names and follows redirects itself, so every run goes through an
in-process proxy that refuses loopback, private and link-local addresses.
On Linux, when the system lets an unprivileged process create user and network
namespaces, each run also happens in a fresh namespace with only a loopback
interface. The proxy handles outbound IP traffic over a private Unix socket.
The server removes that socket and its directory on graceful shutdown.

The network namespace does not isolate the filesystem. yt-dlp and its child
processes can still connect to accessible host Unix sockets without using the
proxy. Do not mount privileged sockets such as `/var/run/docker.sock` into the
server container.

The server logs its isolation mode at startup. Where namespaces are not
allowed (the default Docker seccomp profile,
non-Linux, `kernel.unprivileged_userns_clone=0`) it logs why and runs behind the
proxy alone.

## Quick test — local library

1. In the admin UI, add a `provider_settings` record: `type=local`,
   `enabled=true`, `config={"path":"/path/to/music"}`.
2. `curl -X POST http://127.0.0.1:8090/api/local/scan`
3. `curl http://127.0.0.1:8090/api/collections/tracks/records`

## Not yet ported (tracked in the migration plan)

Sonos devices + discovery, metadata enrichment (MusicBrainz/Deezer), the live
filesystem watcher, smart-playlist refresh, and the deployment cutover
(docker/turbo/CI; deleting `server/` + `db/`).
