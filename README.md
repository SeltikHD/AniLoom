# AniLoom

**Your anime. Your sources. Your terminal.**

AniLoom is a keyboard-first terminal application for anime discovery and authorized playback.

## Install

Build from a local checkout with Go 1.27.5 or later. Put the executable on your PATH and install MPV separately for local playback.

```sh
go build -o aniloom ./cmd/aniloom
./aniloom --version
./aniloom
```

Use `aniloom.exe` on Windows. Native builds are intended for Linux, macOS, and Windows. Use `CGO_ENABLED=1` with a C compiler for SQLite history. Builds with `CGO_ENABLED=0` support discovery and playback without SQLite. The platform build scripts are in [build/](build/). AniLoom currently uses the temporary module path `aniloom.local/aniloom`. Replace it and the matching imports once the final repository URL is established.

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

Run `aniloom` for the search screen, select a title with the arrow keys and Enter, and use Esc to go back. F2 changes the interface language, F3 opens themes, and Ctrl+S opens provider management. English is the default. Set `ANILOOM_LANG=pt-BR` to select Brazilian Portuguese for the interface.

### Provider defaults

| Provider | Role |
| --- | --- |
| Local Library | Read-only scan of configured folders and MPV playback |
| AniList | On-demand metadata search with format and episode counts |
| Crunchyroll | Opens supported official series and episode links in the system browser using its existing session |

AniList streaming links appear in terminal details when they match the Crunchyroll adapter. The UI labels official episode links and series pages. AniLoom validates the URL shape and host. The browser determines content availability and handles playback. AniLoom uses the documented AniList GraphQL API for on-demand queries. [AniList terms of use](https://anilist.gitbook.io/anilist-apiv2-docs/docs/guide/terms-of-use), [rate limits](https://anilist.gitbook.io/anilist-apiv2-docs/docs/guide/rate-limiting).

The inherited online adapters (AnimeDrive, AnimeFire, AnimesDigital, AnimesFHD, AnimesROLL, Goyabu, HiAnime, Miruro, PlutoTV, Pobreflix, Pomfy, StartFlix, and TopCine) are off in the default CLI and TUI. Distribution rights, third-party integrations, and provider terms were unverified in Run 01. `ANILOOM_LEGACY_SOURCES=1` explicitly chooses the upstream compatibility flow for the bare command and legacy flags. Use `aniloom --legacy-help` for those options. Use `aniloom history --legacy` to read legacy watch history. With compatibility mode enabled, `aniloom continue` resumes a legacy entry.

With SQLite enabled, `aniloom history --json` lists current watch history and `aniloom continue` reopens the latest unfinished entry. MPV progress is sampled once per second, saved on changes every 15 seconds and again using the latest sample when MPV exits. Episodes at 90% completion are marked watched. Use `aniloom history mark ID watched` or `unwatched` to set the state manually. Browser playback records a launch and provides no playback position.

### Provider packages and settings

Use `aniloom providers add DIRECTORY` to install a package and `aniloom providers info ID` to review its capabilities and permissions. `aniloom providers enable ID --approve` records approval of the installed version and code. Approved packages join discovery. On Linux, JavaScript execution requires Bubblewrap and working unprivileged namespaces. Use `aniloom providers doctor` to check availability. Repository packages use explicitly configured HTTPS indexes and require Linux isolation to run. Use Ctrl+S in the TUI or `aniloom providers` to manage packages, run health checks, or set external provider priority. See the [provider SDK, trust boundary, and working example](docs/PROVIDERS.md).

Settings and provider packages live under `<user config directory>/aniloom` (`~/.config/aniloom`, `~/Library/Application Support/aniloom`, or `%APPDATA%\aniloom` by default). On Linux and macOS, SQLite history and default downloads use `~/.local/aniloom`. Windows history uses `%LOCALAPPDATA%\AniLoom`; default downloads use `%USERPROFILE%\.local\aniloom`. GoAnime data is separate. Self-update is disabled pending an AniLoom release channel.

## Development

Run focused package tests and build the CLI as described in [AGENTS.md](AGENTS.md). Future work includes guarded segmented streaming, more platform isolation, and an experimental Stremio adapter for authorized sources.

AniLoom is based on [GoAnime](https://github.com/alvarorichard/GoAnime) by Krone and its contributors. The project source uses the [MIT license](LICENSE). See [third-party notices](docs/THIRD_PARTY.md) for bundled assets and dependency obligations.
