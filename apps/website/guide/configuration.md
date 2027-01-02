# Configuration

There are three places a setting can live, and each holds a different kind of
thing.

- **`config.json`**, for what the machine needs: addresses, cache limits. A
  file rather than a table, so it stays readable and editable when the server
  will not start.
- **The database**, for what belongs to the installation and to the people using
  it: source credentials, connections, speakers.
- **The environment**, for startup settings.

## config.json

The server reads it from `/config/config.json` in the container, and from
`config/config.json` next to the binary otherwise. It is written with the
defaults on first start, so there is nothing to create by hand.

| Key | Default | What it is |
|---|---|---|
| `listenAddr` | empty | Interface and port the server accepts connections on. `0.0.0.0:8090` opens it to the network; empty leaves PocketBase's own default, `127.0.0.1:8090`. An explicit `--http` on the command line wins, which is what the container's entrypoint passes, so this key does nothing there. |
| `publicUrl` | `http://localhost:8090` | The address of this server as seen from outside the browser. Speakers fetch the audio from it themselves, so it has to be one they can reach. |
| `cacheDir` | `cache`, beside the executable | Where audio from remote sources is kept, which in the container is the `/app/cache` volume. |
| `cacheMaxFiles` | `500` | How many files the cache holds before the oldest are dropped. |
| `cacheMaxSize` | `5368709120` (5 GiB) | How large it may grow, in bytes. |
| `registrationAllowed` | `false` | Whether anyone may sign themselves up. The first account is always allowed, so a fresh install can be set up. |
| `oidcRegistrationAllowed` | `false` | Whether a first sign-in through the OIDC provider creates its account, even with `registrationAllowed` off. |

`listenAddr`, `publicUrl`, `registrationAllowed` and `oidcRegistrationAllowed`
are also on the **Admin → Settings** screen, which writes the same file. `publicUrl` has a
**Detect** button there: the server lists the addresses it actually has on the
network and you pick one. A change to `listenAddr` applies at the next restart;
the others take effect at once.

::: warning
`localhost`, `127.0.0.1` and `::1` mean "this machine" to whatever reads them,
and what reads this one is the speaker. The server refuses to play to a speaker
rather than hand over an address it would resolve to itself, so playback answers
`400` until this is a real address on the network. Leaving the key empty comes to
the same thing: the default, `http://localhost:8090`, takes over. Behind a
reverse proxy, the address to put here is the proxy's.
:::

## Environment variables

| Variable | What it does |
|---|---|
| `CONFIG_FILE` | Where `config.json` lives. The image sets it to `/config/config.json`. |
| `PB_SUPERUSER_EMAIL` | Creates or updates a PocketBase superuser at startup. |
| `PB_SUPERUSER_PASSWORD` | That superuser's password. |
| `PUBLIC_DIR` | A built client to serve instead of the one compiled into the binary. Rarely wanted. |
| `MELODY_AUTOMIGRATE` | `true` writes new migration files as collections change. For development only. |

::: warning
Earlier versions took `SERVER_URL`, `CACHE_DIR`, `CACHE_MAX_FILES` and
`CACHE_MAX_SIZE` from the environment. They are gone. If you are carrying an old
compose file, the values belong in `config.json` now, and the ones left in the
environment do nothing.
:::

## Ask Melody

Ask Melody is optional. Until it is configured, only administrators see
the sparkle icon next to the bell. Select it for initial setup, or go to
**Admin → Settings → Ask Melody**. Choose a service from the menu.
After setup the card shows the status, service and model. **Edit** opens
the current settings. To switch providers, choose a different **Service**
in that panel. The current service stays in place until you successfully
test the new custom server and select **Save**, or authorize OpenRouter.

**OpenRouter**: open Melody Manager in a browser using HTTPS or localhost.
Choose **OpenRouter → Connect OpenRouter** and sign in when the new window opens.
The account pays for requests from **all listeners**. Set a spending limit
when authorizing if needed. Approval activates OpenRouter and replaces the previous
provider without closing the settings panel. [Auto Router](https://openrouter.ai/docs/guides/routing/routers/auto-router)
chooses a model for each request. You can pick a specific model in settings later.
There is no key to copy and signing in sends no test prompt.

**Custom server**: enter the API base URL and, if required, an API key.
Select **Model name** to see available models. Type to filter the list or
enter a model name directly, even if the server doesn't list it.

**Test connection** checks whether the model can call a tool and answer
using its result. It uses a test function, not your library. The check can
make several billable requests. It reports either native tool support or
JSON compatibility mode. Both modes can search the same catalog.
Neither browsing nor testing changes the active settings.
Choose **Save** to apply them immediately. No restart is needed.

The model must support OpenAI-compatible Chat Completions with JSON output.
Melody tries native function calling unless you saved a JSON-only test result.
If the service rejects tools, Melody requests searches in JSON instead.
It also falls back to JSON object mode if the service rejects JSON schemas.
Use a URL reachable from the server, including the API prefix but
not `/chat/completions`. For example, for an Ollama service named `ollama`
on the same Docker network, enter `http://ollama:11434/v1` and the name of
an installed model such as `qwen3:8b`. Use HTTPS for remote services.

The server stores the key in its database and never returns it to the app.
Leaving the field blank retains it for the same address only.
On smaller screens, open the **⋯** menu next to **Edit** for these actions.
**Disable** hides the assistant and stops new requests without removing the
settings or key. Use **Re-enable** to restore access. **Delete** permanently removes
the settings and key from Melody Manager after confirmation.
To revoke an OpenRouter key at the provider too,
use [OpenRouter keys](https://openrouter.ai/keys). All signed-in users can
make requests billed to the configured key.
Set a spending limit with the provider if needed. Melody Manager allows one
active request per account and four across the server, including connection
tests. Each account starts with 40 requests and regains one every 15 seconds,
up to 40. Each model call requests at most 2,048 output tokens. A question
can involve multiple calls, for example when searching the library.

Use **Ctrl+I** (**⌘I** on Mac) to open or close Ask Melody.

When you first open Ask Melody, review what the AI service selected by your
administrator can receive. This may be an external service. **I agree** covers
both messages and library searches for your account on this device. Choose
**Not now** to close the dialog without sharing anything. Every other feature
works without Ask Melody.
Select a suggestion to send it immediately, or type your own
question and press **Send**. Only sending a message contacts the provider.
It receives up to five recent prompts, the previous model reply and the
assistant instructions, including which music sources you can search and
what each supports. Closing the dialog or following a link in an answer
keeps your conversation and draft in memory in this tab. Reopen Ask Melody
to continue. **New conversation**, reloading the tab or signing out clears
the thread. If the server restarts, start a new conversation to continue.

Melody can search your library by keyword, artist, album, genre or year.
No catalog sample is sent with your question. Each search appears in the
conversation. The AI receives the match count and up to 12 matching titles
with artists, albums, genres and years per search, up to four searches per
question. Audio, ratings and listening history are not sent to the AI.

Select the shield and confirm **Withdraw consent** to clear the conversation
and stop sharing. Changing the service, model or API key requires fresh consent.

Ask a music question, discover artists and albums, find a track or explore
your listening habits. Melody Manager looks up your music and statistics on your server.
Suggestions outside your library open a search when selected. For a playlist,
try “Make me a 30-minute mix of my recent additions”, then “Only my favorites”.
Nothing plays or gets saved until you choose an action.

Try “Play my most played track from this album” or “Show me my five most
recently added jazz favorites”. Melody Manager applies the filters across
all matching tracks, even when the assistant has only seen one page of search
results. Tracks you have never played don't appear in most-played rankings.

Try “Find me some jazz” to search for tracks across your connected sources.
Name a source to search only there, as in “Find jazz on SoundCloud” or
“Find a jazz album on Bandcamp”. Ask Melody sends the keywords to the
matching services right away. You see the sources and results in the chat;
the AI service does not receive those results. Nothing is imported unless
you choose **Add to library**.
For YouTube results, select **Preview the tracks** to see how a video
will be split into tracks before you add it.

Try “Like the current track”, “Pause playback” or “Repeat this song”.
Check the proposed action and select it to apply it. Playback controls follow
the current track, so you can reuse them when the song changes. Ratings stay
with the song that was playing when you asked. The player does not send the
current track or your rating to the AI.

Ask “Change the theme” to see the choices in the chat, or try “Switch to
Vinyl in light mode”. Select **Apply** to save a suggestion to your profile.
You can also change the same settings under **Appearance** without using AI.

In the web player or terminal, try “Queue this album next”, “Add this song to my Drive
playlist”, “Make the album covers larger” or “Show me my sessions”.
Choose the matching item if more than one has the same name. Review the
proposal before applying it. For account settings, music sources and
administration, Melody can open the appropriate controls. Enter passwords
and keys in those forms, not in chat. Your account permissions still apply.
The terminal offers browser links for controls that require the web player.

## Sign-in with OIDC

People can sign in through any OpenID Connect provider as well as with a
password. An administrator sets it up under
**Admin → Settings → Sign in with OIDC**: the issuer URL, a client ID and a
client secret. The server reads the provider's
`/.well-known/openid-configuration` when the form is saved, and keeps the result
in the database with the rest of the installation's credentials. The screen also
shows the redirect URI to register in the provider:
`<address of the app>/api/oauth2-redirect`.

A sign-in finds its account by the provider's identity, then by email. Saving a
different issuer, or turning OIDC off, forgets the identities already linked, so
accounts are matched by email again on their next sign-in. With
**Create accounts on first OIDC sign-in** off, someone without an account with
that email is refused; turned on, the account is created, and who may sign in is
decided in the provider.

::: warning
The email only counts when the provider calls it verified (`email_verified`).
Since 2025.10, Authentik's default `email` scope mapping says it is not: give the
provider a custom `email` scope mapping, as described in
[Authentik's documentation](https://docs.goauthentik.io/add-secure-apps/providers/oauth2/verify-email-address/).
Without it, a sign-in that would need the email answers that the provider sent no
verified address.
:::

The first OIDC sign-in of an existing account whose email was never verified,
which is every account made with a password here, gives it a random password:
PocketBase does so to stop an account created in advance by someone else being
taken over. Sign in through the provider from then on, or have an administrator
set a new password from **Admin → Users**.

### Example: Authentik

1. **Applications → Applications → Create with provider**, provider type
   **OAuth2/OpenID Connect**, client type **Confidential**.
2. Redirect URI: the one shown on the settings screen, for example
   `https://music.example.com/api/oauth2-redirect`.
3. Copy the client ID and secret into the settings screen. The issuer URL is
   `https://<authentik>/application/o/<application slug>/`.

## Sources

A source is configured in two halves, which never overlap.

**Server settings**, one row per source type, hold what belongs to the
installation: the local library path, the YouTube download path and shared
cookies, the Spotify application credentials. They also carry a server-wide
on/off switch, and only an administrator can read them.

**Connections**, one per person per source, hold what belongs to that person:
their Spotify token. An empty connection is simply an opt-in, which is all
YouTube, SoundCloud and Bandcamp need. Nobody reads anyone else's.

| Source | Server settings | Personal connection |
|---|---|---|
| Local | `path`, required | none: it is the server's own library |
| YouTube | `downloadPath`, optional shared `cookies` | opt-in |
| SoundCloud | none | opt-in |
| Bandcamp | none | opt-in |
| Spotify | `clientId`, `clientSecret` | opt-in, OAuth token |

For YouTube, an administrator can paste cookies in Netscape format into the
server settings. They are used for every listener; take them from an account
dedicated to the server, not from a personal one.

A source is usable when it is enabled server-wide and, where a person can
connect to it, when that person has. Library filters show active sources even
when they have no tracks yet. Search filters show the configured local library
and connected personal sources. URL previews and imports follow the same rule:
a source that is disabled, unconfigured or unlinked cannot start a new external
operation, while its existing library content remains available.

### Spotify

Spotify supplies tracks, albums and playlists, but not audio: yt-dlp cannot
extract it. Playback for a Spotify result is resolved through a source that can
stream. Treat it as a catalogue you browse with, not as somewhere music comes
from.

The client ID and secret come from an application you create at
[developer.spotify.com](https://developer.spotify.com/dashboard). An
administrator sets them once, under the Spotify source; each person then
connects their own account to it.

### Local files

The path is the one **inside the container**. Mounting `/srv/music` at `/music`
means the path to give the app is `/music`.

The folder is scanned when you save it, and watched afterwards: a file that
appears is imported on its own. Titles, artists, albums, years, genres and
covers all come from the tags in the files.

At server startup the library is also checked for locally available audio;
album and artist metadata is reused within that pass.

## Cache

Audio fetched from YouTube, SoundCloud and Bandcamp is kept on disk so it is
fetched once. When the cache passes `cacheMaxFiles` or `cacheMaxSize`, the
oldest files go first. Deleting the directory costs nothing but a re-fetch.

Transcoded audio is cached the same way: a FLAC sent to a speaker that cannot
decode it is converted once, not on every play.

## Data

`/app/pb_data` holds the database, the uploaded covers and the authentication
keys. It is the one directory that matters. Back it up; everything else can be
rebuilt.

PocketBase runs inside the server binary and provides the database, the
authentication and an admin UI at `/_/` for the raw collections. You should not
need it day to day.
