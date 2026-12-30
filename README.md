# AniLoom

**Your anime. Your sources. Your terminal.**

AniLoom is a keyboard-first terminal application for anime discovery and authorized playback.

## Install

The first alpha targets Linux amd64 with SQLite watch history. The Linux arm64, Windows amd64, and macOS amd64/arm64 archives are experimental portable builds with discovery and playback. They omit SQLite history and resume. See the [alpha release notes](docs/v0.1.0-alpha.md) for verification and limitations.

Build from source with Go 1.27.5 or later and a C compiler for SQLite:

```sh
git clone https://github.com/SeltikHD/AniLoom.git
cd AniLoom
CGO_ENABLED=1 go build -o aniloom ./cmd/aniloom
./aniloom doctor
./aniloom
```

Install MPV for native playback and Bubblewrap for Linux JavaScript providers. Linux repository packages also need working unprivileged namespaces. Use `go install ./cmd/aniloom` from the checkout for a local PATH install. On Windows, use `aniloom.exe`.


## Use

```sh
aniloom search "Frieren" --json
aniloom providers list
aniloom doctor
aniloom watch --provider crunchyroll 'https://www.crunchyroll.com/watch/EPISODE_ID'
```

For a local library, set `ANILOOM_LIBRARY_DIRS` to the directories you want scanned. Separate paths with `:` on Linux/macOS or `;` on Windows. Each top-level folder is one title. Local discovery recognizes filenames such as `S02E05` and directories such as `Season 2`. Without `--season`, the CLI numbers files across the title. Loose files appear as single-episode titles. In the TUI, type `local: TITLE` to search only your library. Select a local title to link, change, or remove an explicit AniList association. Associations apply to one top-level title. Use separate top-level folders when different seasons need different links. Searches scan the configured folders, and `aniloom library refresh` checks the scan on demand.

```sh
export ANILOOM_LIBRARY_DIRS="$HOME/Videos/Anime"
aniloom search --provider local "Frieren"
aniloom watch "Frieren" --provider local --episode 5
```

Run `aniloom` for the search screen. Press F5 to configure or browse your Local Library, add providers, or find account setup. Use the arrow keys and Enter to select, and Esc to go back. F2 changes the interface language, F3 opens themes, Ctrl+S opens providers and repositories, and Ctrl+P opens playback preferences. Ctrl+F toggles the highlighted favorite in search results. English is the default. Set `ANILOOM_LANG=pt-BR` to select Brazilian Portuguese for the interface.

### Provider defaults

| Provider | Role |
| --- | --- |
| Local Library | Read-only scan of configured folders and MPV playback |
| AniList | On-demand metadata search with format and episode counts |
| Crunchyroll | Opens supported official series and episode links in the system browser using its existing session |

AniList details prefer available official Crunchyroll episode links. Series links and the official search page are fallbacks. AniLoom validates the official URL shape and host. The browser handles availability and playback. AniLoom uses the documented AniList GraphQL API for on-demand queries. [AniList terms of use](https://anilist.gitbook.io/anilist-apiv2-docs/docs/guide/terms-of-use), [rate limits](https://anilist.gitbook.io/anilist-apiv2-docs/docs/guide/rate-limiting).

The inherited online adapters (AnimeDrive, AnimeFire, AnimesDigital, AnimesFHD, AnimesROLL, Goyabu, HiAnime, Miruro, PlutoTV, Pobreflix, Pomfy, StartFlix, and TopCine) are off in the default CLI and TUI. Distribution rights, third-party integrations, and provider terms were unverified in Run 01. `ANILOOM_LEGACY_SOURCES=1` explicitly chooses the upstream compatibility flow for the bare command and legacy flags. Use `aniloom --legacy-help` for those options. Use `aniloom history --legacy` to read legacy watch history. With compatibility mode enabled, `aniloom continue` resumes a legacy entry.

With SQLite enabled, `aniloom history --json` lists current watch history and `aniloom continue` reopens the latest unfinished entry. MPV progress is sampled once per second, saved on changes every 15 seconds and again using the latest sample when MPV exits. Episodes at 90% completion are marked watched. Use `aniloom history mark ID watched` or `unwatched` to set the state manually. Browser playback records a launch and provides no playback position.

### Playback preferences

```sh
aniloom preferences set --height 1080 --audio ja --subtitles pt-BR
aniloom preferences set --manual-hls
```

A height of `0` lets the player choose. Otherwise the relay picks the highest advertised variant at or below the preference, or the lowest variant if all are higher. With manual HLS choices enabled, the TUI offers advertised resolutions and rendition languages when present. MPV handles missing language preferences and embedded tracks. Use `--subtitles off` to disable subtitles. A preferred audio language chooses a track; availability and dub labels depend on the source.

### Provider packages and settings

Use `aniloom providers add DIRECTORY` to install a package and `aniloom providers info ID` to review its capabilities and permissions. `aniloom providers enable ID --approve` records approval of the installed version and code. Approved packages join discovery. On Linux, JavaScript execution requires Bubblewrap and working unprivileged namespaces. Use `aniloom providers doctor` to check availability. Repository packages use explicitly configured HTTPS indexes and require Linux isolation to run. Use Ctrl+S in the TUI or `aniloom providers` to manage packages, run health checks, or set external provider priority. See the [provider SDK, trust boundary, and working example](docs/PROVIDERS.md).

Settings and provider packages live under `<user config directory>/aniloom` (`~/.config/aniloom`, `~/Library/Application Support/aniloom`, or `%APPDATA%\aniloom` by default). On Linux and macOS, SQLite history and default downloads use `~/.local/aniloom`. Windows history uses `%LOCALAPPDATA%\AniLoom`; default downloads use `%USERPROFILE%\.local\aniloom`. GoAnime data is separate. Self-update is disabled pending an AniLoom release channel.

### Optional AniList account

Register an application in AniList with the PIN redirect URI `https://anilist.co/api/v2/oauth/pin`. Set `ANILOOM_ANILIST_CLIENT_ID` to your application's numeric ID. Open the URL from `aniloom anilist auth-url` in your browser, then paste the PIN access token into `aniloom anilist login`. The terminal input is hidden. On Linux, AniLoom prefers Secret Service through `secret-tool`. If unavailable, use `aniloom anilist login --allow-file` to explicitly permit restricted file storage. macOS and Windows currently use that fallback. On Windows the file inherits the config directory’s access controls. [AniList PIN flow](https://docs.anilist.co/guide/auth/).

- `aniloom anilist list` and `aniloom anilist favorites` retrieve account data.
- `aniloom anilist sync 123 6` previews sending episode progress 6 for AniList ID 123. Use `--history ROW_ID` instead for a watched Local Library entry with an explicit AniList link.
- To apply after review, run `aniloom anilist sync --expect UPDATED_AT --status CURRENT 123 6` with the previewed revision. Use revision 0 for a new entry. Status is optional. Higher remote progress and changed revisions are rejected. AniList has no atomic compare-and-set here, so concurrent edits between the final read and mutation remain possible.
- `aniloom anilist migrate` moves an existing restricted token file into an available Linux keyring. `aniloom anilist logout` clears the stored token. Account access is optional, and sync runs only when requested.

## Development

[Issues](https://github.com/SeltikHD/AniLoom/issues) · [Contributing](CONTRIBUTING.md) · [Release workflow](docs/RELEASE.md)

Run focused package tests and build the CLI as described in [AGENTS.md](AGENTS.md). Future work includes broader segmented format support, more platform isolation, and additional Stremio interoperability.

AniLoom is based on [GoAnime](https://github.com/alvarorichard/GoAnime) by Krone and its contributors. The project source uses the [MIT license](LICENSE). See [third-party notices](docs/THIRD_PARTY.md) for bundled assets and dependency obligations.
