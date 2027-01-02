# Melody Manager

Your music, wherever it lives, in one place. Melody Manager brings together the
files on your server and what you follow on YouTube, Spotify, SoundCloud and
Bandcamp, then plays any of it in your browser or out loud on a Sonos speaker or
a Chromecast.

It runs on your own machine, in one container, and nothing about your library
leaves it.

![The home screen](apps/website/public/screenshots/home.jpg)

## What it does

- **One library from several sources.** Local files are scanned and tagged from
  the folder you point at. The other sources are searched and imported alongside
  them, and a track from any of them plays the same way.
- **Plays where you are.** In the browser, in a window of its own outside the
  browser, or on a speaker on the network. Sonos and Chromecast speakers are
  discovered on their own; what a speaker cannot decode is transcoded on the way
  to it.
- **Yours to organise.** Albums, artists, playlists, likes, listening history and
  statistics, with covers resolved at import.
- **Several people, one server.** Each account has its own library, its own
  playlists and its own connections to the sources it uses.
- **Optional Ask Melody.** Describe a playlist, refine it and choose whether
  to play or save it. Ask Melody needs your agreement to share recent messages
  and matching track details with the [configured model](apps/website/guide/configuration.md#ask-melody).
  No other feature requires AI.
- **English and French**, light and dark, and a progressive web app a phone can
  install from the browser. An Android build is attached to each release.

## Screenshots

| Browse a source | An album, playing |
|---|---|
| ![The local library](apps/website/public/screenshots/library.jpg) | ![An album page](apps/website/public/screenshots/album.jpg) |

Sources sit side by side, and a track from any of them plays the same way:

![The sources screen](apps/website/public/screenshots/sources.jpg)

Speakers found on the network are offered as soon as they answer:

![The devices screen](apps/website/public/screenshots/devices.jpg)

<sub>The library in these screenshots is made of releases from the Musictrade
netlabel by Softspace, KraftiM, Doc &amp; Lena Selyanina, Lena Selyanina and
Cvijaxo, published under
[CC BY](https://creativecommons.org/licenses/by/3.0/), alongside singles from
NoCopyrightSounds.</sub>

## Install

Run the [installer](install.sh) in your terminal and choose `server`, `cli` or
`desktop`. Only the server needs Docker.

```bash
curl -fsSL https://raw.githubusercontent.com/KevinBonnoron/melody-manager/main/install.sh | bash
```

For `server`, run the command in the folder where you want `docker-compose.yml`
and `config/config.json`. The installer asks about your music folder, speaker
discovery, port and server address. Use an address your speakers can reach,
not `localhost`. The installer writes the files but doesn't start the server.

Or write it yourself. Put this in `docker-compose.yml` and mount the directory
your music is in:

```yaml
services:
  melody-manager:
    image: ghcr.io/kevinbonnoron/melody-manager:latest
    container_name: melody-manager
    ports:
      - "8090:8090"
    volumes:
      - melody-manager-data:/app/pb_data
      - melody-manager-cache:/app/cache
      - ./config:/config
      # Your music, read-only. The path on the right is what you give the app.
      - /path/to/your/music:/music:ro
    restart: unless-stopped

volumes:
  melody-manager-data:
  melody-manager-cache:
```

Then:

```bash
docker compose up -d
```

Open <http://localhost:8090>. The first account you create is the administrator,
and sign-ups are closed after it unless you open them again from the settings.

Melody Manager runs on `linux/amd64` and `linux/arm64`, so a Raspberry Pi 4 or
newer will do.

### Install a client

- `cli` installs `~/.local/bin/melody` on Linux and macOS (`amd64` and `arm64`).
  It needs `mpv` or `ffplay`.
- `desktop` installs the app and its application-menu entry on Linux (`amd64`
  and `arm64`). It needs GTK 4 and WebKitGTK 6.0.

Both use the latest GitHub release. To skip the menu, replace `| bash` in the
install command with `| bash -s -- --cli` or `| bash -s -- --desktop`.
Add `--release vX.Y.Z` to choose a release or `--prefix PATH` to change
`~/.local`. For automation, see [scripted installs](apps/website/guide/getting-started.md#scripted-installs).

Each release also includes Windows terminal binaries (`amd64` and `arm64`),
a Windows desktop archive (`amd64`), and macOS desktop archives (`amd64` and
`arm64`).

On Windows, install the terminal player from PowerShell. Use
`melody-cli-windows-arm64.exe` instead on an ARM64 machine:

```powershell
$asset = "melody-cli-windows-amd64.exe"
$base = "https://github.com/KevinBonnoron/melody-manager/releases/latest/download"
Invoke-WebRequest "$base/$asset" -OutFile $asset
Invoke-WebRequest "$base/melody-cli-checksums.txt" -OutFile "melody-cli-checksums.txt"
$expected = ((Get-Content "melody-cli-checksums.txt" |
  Where-Object { $_.EndsWith(" $asset") }) -split " ")[0]
$actual = (Get-FileHash $asset -Algorithm SHA256).Hash.ToLower()
if ($actual -ne $expected) { throw "CLI checksum mismatch" }
$installDir = "$env:LOCALAPPDATA\Programs\Melody Manager"
New-Item -ItemType Directory -Force $installDir | Out-Null
Move-Item -Force $asset "$installDir\melody.exe"
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (($userPath -split ";") -notcontains $installDir) {
  [Environment]::SetEnvironmentVariable("Path", "$userPath;$installDir", "User")
}
```

Open a new terminal and run `melody`. To install a specific release, replace
`latest/download` in `$base` with `download/vX.Y.Z`.

macOS desktop archives are unsigned and unnotarized. Verify the downloaded
archive with `shasum -a 256 -c <checksum-file>` and extract it. In Finder,
Control-click `melody-manager`, choose **Open**, then confirm with **Open**.
macOS only asks for this override on the first launch.

### Release candidates

To test upcoming changes, replace `:latest` with `:rc` in Compose, then run
`docker compose pull melody-manager` and `docker compose up -d`. To stay on a
specific build, use a tag such as `:0.4.0-rc.2`. Use `--release v0.4.0-rc.2`
with the client installer or pick a **Pre-release** on
[GitHub](https://github.com/KevinBonnoron/melody-manager/releases) for the
server, CLI, desktop and Android downloads.

Use a separate data volume or back up `/app/pb_data` first. A candidate may
migrate the database. Returning to `:latest` may require restoring that backup.

Once release-please proposes a version, each PR merged into `main` that changes
a shipped component, its dependencies or its build gets a candidate. Numbering
starts at `rc.1` for each proposed version. Documentation-only changes and
direct pushes don't publish candidates.

The release PR's required `builds` check compares its inputs with
`source-fingerprint.txt` from the newest candidate for that version. If the
candidate is still building, rerun the failed check after publication. If the
inputs differ, publish a new candidate before merging. Stable releases rebuild
from the same sources with the final version and a higher Android version code;
the binaries are not byte-for-byte copies.

## First run

1. **Create your account.** The first one becomes the administrator.
2. **Point the local source at your music.** The welcome screen lists every
   source; open **Local** and give it the path inside the container, `/music` in
   the compose file above. The folder is scanned straight away, and again
   whenever a file appears in it. Each file path has at most one local track,
   including when scans overlap; upgrading removes duplicate records for the
   same path and keeps the oldest one.
3. **Connect the sources you use.** YouTube, SoundCloud and Bandcamp need
   nothing but to be switched on. Spotify needs an application of your own; the
   [configuration guide](https://kevinbonnoron.github.io/melody-manager/guide/configuration)
   says where to get the credentials.

That is enough to listen. Everything else can wait until you want it.

## Listening from a terminal

The terminal player needs Go 1.26 or newer, [Task](https://taskfile.dev/), and
either `mpv` or `ffplay` installed on the listening machine. From the repository:

```bash
task cli -- auth login https://your-server
task cli -- auth status
task cli
```

With the installed binary, use `melody auth login [server]`, then `melody`.
Login prompts for the server URL if omitted. In a terminal, choose how to sign
in, or specify the method directly:

- `melody auth login --method browser` opens the approval page on this computer.
- `melody auth login --method code` prints the address instead, useful over SSH.
- `melody auth login --method password` prompts for email and password in the
  terminal. This is also the default when input is piped.

For browser and code login, sign in on the web if needed, enter the one-time
code shown by your terminal and approve access. The code expires after five
minutes. Only approve a code from your own terminal. The terminal gets a
separate session; signing it out does not sign out your browser.

The session is saved under `$XDG_CONFIG_HOME/melody-manager/session.json` (or
`~/.config/melody-manager/session.json`) with permissions restricted to your user.
The player verifies the session before opening. If you're not signed in, it
exits with an error instead of prompting. `melody auth status` checks the session
and shows the account and server. Use `melody auth logout` to revoke the session
and remove the local copy, or `melody --help` for usage.

If your administrator has configured [Ask Melody](apps/website/guide/configuration.md#ask-melody),
press `a` in the player, or type `:ask Find a jazz album` and press Enter.
You can also start the player with `melody ask "Find a jazz album"`.
Use Tab or Shift+Tab to select a choice and Enter to confirm. After the first
consent prompt, review your question and press Enter to send it. Melody
shows library searches in the conversation. Esc returns to the player.
Press `a` to resume the conversation and draft until you quit. Use Ctrl+N
to start over and Ctrl+R to withdraw consent. Use Tab to select a reply action, then
Enter to apply it. Try “Like the current track”, “Skip this song” or “Repeat
this track”. The player shows the target before you act. Your playing track
and your library selection are separate. Saving a playlist, importing music
and quitting require confirmation.
Ask “Queue this album next”, “Show my queue”, “Add the current track to
my Drive playlist” or “Change the cover size to large”. The terminal
identifies the affected item before you confirm. Account preferences
can affect the web player. For controls that need a form, choose the
browser action to open the corresponding page on your server.
Playlist previews show up to four tracks. Choose **Show all** to expand the list.
Use the left and right arrows to move between actions. Play and save always
use the full selection.
For albums in your library, choose **Play album** to start playback or
**Open album** to browse the tracks.

Wide terminals preview the selected album beside the library. Narrow terminals
show one pane at a time. Press Tab to switch between albums and tracks.
Press `:` or Ctrl+P to find a command by typing part of its name. Search for `theme` and
hover over a theme or use the arrow keys to preview it. Click or press Enter
to save it for future launches, or Esc to keep the previous theme. The choice
lives in `preferences.json` beside `session.json` and survives sign-out.
Search for `melody` to preview the web app’s violet, fuchsia, rose, orange,
amber, lime, emerald, cyan and sky accents. Set `MELODY_THEME` to `melody-`
followed by the colour name (for example `melody-violet`), `terminal`
(default), `catppuccin`, `tokyo-night` or `gruvbox` to override the saved
theme at startup.

Click an album to open it. Click a track to select it, then press Enter or
double-click the track to play it. This also applies to search results.
Scroll with the wheel over either list. Click the playback indicator to pause
or resume, the progress bar to seek, or a shortcut label to use it.
Click outside a panel to dismiss it.

Browse albums and tracks with the arrow keys or `h`/`j`/`k`/`l`; Enter opens an album or
plays a track; selecting the current track pauses or resumes it instead of
restarting it. Use `/` or Ctrl+K to search by album, artist or track.
Matching albums appear before tracks. On wider terminals the second pane shows
the selected album, with the matching track highlighted. Tab switches between
results and tracks, including on narrow terminals. Enter opens an album or plays
a track. Right plays the selection without closing search. Esc restores the
previous screen. On a selected
track, `f` toggles like and `d` toggles dislike. In search, letters always
go into the query. The current
rating is shown next to the title. Album tracks follow disc and track numbers or chapter start times,
as in the web player.
Covers use native terminal graphics when supported, otherwise coloured cells.
Set `MELODY_IMAGES` to `kitty` to force the Kitty protocol, `blocks` to use
text cells, or `none` to hide covers. `NO_COLOR` selects monochrome text.
Press `?` while browsing to open the complete
keyboard shortcuts panel, and Esc to close it. During playback, Space pauses or
resumes, `,` and `.` seek five seconds backward or forward (hold to repeat),
and `n`/`p` skip to the next/previous track. Hold `n`/`p` to fast-forward
or rewind and release to commit the preview. Terminals that report key
releases skip immediately on release. Other terminals send repeated letters,
so the CLI waits up to 650 ms for the first repeat and treats a rapid third
press as a hold. Once the CLI receives a release for `n` or `p`, it allows
up to 1.35 seconds for slower repeats, reverting to the shorter timeout if
a release is lost. Set `MELODY_KEY_REPEAT_TIMEOUT` just above your keyboard's
initial repeat delay to override these defaults (for example, `400ms`, up to `10s`).
Press `s` to leave shared playback, `r` to cycle repeat
off/all/one or `q` to quit immediately, without Enter.
The terminal appears in the web player's device selector. Starting or resuming
from the terminal selects only that terminal, as starting in a browser does;
other devices can be added afterward from the web selector. Playback, the queue
and repeat state then remain shared instead of running an independent
terminal-only session.

MP4/M4A tracks, and tracks started away from the beginning, are downloaded to a
temporary file because seeking requires a seekable input. This can delay their
start and requires temporary disk space. The file is removed after playback.

## Playing on a speaker

A speaker fetches the audio from the server itself rather than through your
browser, so it has to be able to reach the server by an address that is not
`localhost`. Set that address once, under **Admin → Settings**, to the
one your machine has on the network (`http://192.168.1.20:8090`, say).

Sonos and Chromecast speakers are then discovered on their own and appear under
**Devices**. Discovery is multicast and multicast does not cross a router, which
includes a Docker bridge network despite the name, so either run the container
with `network_mode: host` or type the speaker's address in by hand. The
[devices guide](https://kevinbonnoron.github.io/melody-manager/guide/devices)
goes through both.

## Documentation

The full guides live at
**[kevinbonnoron.github.io/melody-manager](https://kevinbonnoron.github.io/melody-manager/)**:
installation, configuration, Docker, speakers and the HTTP API.

## Development

The repository ships a Nix dev shell with Go, Bun, Task, FFmpeg, yt-dlp and
Deno. With [direnv](https://direnv.net), `direnv allow` loads it; otherwise
`nix develop`.

```bash
task dev
```

That runs the Go server on `http://localhost:8090`, rebuilt and restarted
whenever a Go file changes, and the client on `http://localhost:5173` once the
server answers. `task --list` has the rest: `build`, `lint`, `type-check`,
`test`, `test:e2e`, `desktop`.

The server is a single Go binary with [PocketBase](https://pocketbase.io)
embedded, serving the database, the authentication, its own `/api` endpoints and
the built [React](https://react.dev) client. The
[architecture notes](https://kevinbonnoron.github.io/melody-manager/guide/docker)
have the details.

## Licence

MIT. See [LICENSE](LICENSE).
