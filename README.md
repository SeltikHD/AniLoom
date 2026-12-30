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

For a local library, set `ANILOOM_LIBRARY_DIRS` to the directories you want scanned. Separate paths with `:` on Linux/macOS or `;` on Windows. Each top-level folder is one title and its files, including subfolders, are numbered in path order. Loose video files appear as single-episode titles. Use zero-padded episode filenames for predictable ordering.

```sh
export ANILOOM_LIBRARY_DIRS="$HOME/Videos/Anime"
aniloom search --provider local "Frieren"
aniloom watch "Frieren" --provider local --episode 5
```

Run `aniloom` for the search screen, select a title with the arrow keys and Enter, and use Esc to go back. F2 changes the interface language and F3 opens themes. English is the default. Set `ANILOOM_LANG=pt-BR` to select Brazilian Portuguese for the interface.

### Provider defaults

| Provider | Role |
| --- | --- |
| Local Library | Read-only scan of configured folders and MPV playback |
| AniList | On-demand metadata search with format and episode counts |
| Crunchyroll | Opens supported official series and episode links in the system browser using its existing session |

AniList streaming links appear in terminal details when they match the Crunchyroll adapter. Service availability and playback are handled by the browser. AniLoom uses the documented AniList GraphQL API for on-demand queries. [AniList terms of use](https://anilist.gitbook.io/anilist-apiv2-docs/docs/guide/terms-of-use), [rate limits](https://anilist.gitbook.io/anilist-apiv2-docs/docs/guide/rate-limiting).

The inherited online adapters (AnimeDrive, AnimeFire, AnimesDigital, AnimesFHD, AnimesROLL, Goyabu, HiAnime, Miruro, PlutoTV, Pobreflix, Pomfy, StartFlix, and TopCine) are off in the default CLI and TUI. Distribution rights, third-party integrations, and provider terms were unverified in Run 01. `ANILOOM_LEGACY_SOURCES=1` explicitly chooses the upstream compatibility flow for the bare command and legacy flags. Use `aniloom --legacy-help` for those options. `aniloom history` reads AniLoom's SQLite watch history and `aniloom continue` resumes a legacy entry when compatibility mode is enabled. The new local and browser playback routes do not yet record episode progress.

### Provider packages and settings

Use `aniloom providers add DIRECTORY` to install a package and `aniloom providers info ID` to review its capabilities and permissions. `aniloom providers enable ID --approve` records approval of the installed version and code. The JavaScript runtime is deferred. See the [provider manifest and example](docs/PROVIDERS.md).

Settings and provider packages live under `<user config directory>/aniloom` (`~/.config/aniloom`, `~/Library/Application Support/aniloom`, or `%APPDATA%\aniloom` by default). On Linux and macOS, SQLite history and default downloads use `~/.local/aniloom`. Windows history uses `%LOCALAPPDATA%\AniLoom`; default downloads use `%USERPROFILE%\.local\aniloom`. GoAnime data is separate. Self-update is disabled pending an AniLoom release channel.

## Development

Run focused package tests and build the CLI as described in [AGENTS.md](AGENTS.md). Next priorities are an isolated provider runtime, local episode progress, and richer discovery and provider controls in the TUI.

AniLoom is based on [GoAnime](https://github.com/alvarorichard/GoAnime) by Krone and its contributors. The project source uses the [MIT license](LICENSE). See [third-party notices](docs/THIRD_PARTY.md) for bundled assets and dependency obligations.
