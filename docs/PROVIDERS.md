# Provider SDK v1 package format

AniLoom installs local JavaScript packages and runs enabled providers through SDK v1. The Go provider contract is defined in [internal/provider/provider.go](../internal/provider/provider.go).

A package directory contains `manifest.json`, a JavaScript entry point, and an optional `README.md`. See the [synthetic package](../examples/providers/synthetic/).

| Field | Meaning |
| --- | --- |
| `id` | Unique lower-case identifier, starting with a letter, followed by letters, digits, or hyphens. Built-in IDs are reserved. |
| `name`, `description`, `author` | Required display and attribution text |
| `version` | Numeric `major.minor.patch` |
| `sdk_version` | `1` |
| `languages` | Language tags such as `en` and `pt-BR` |
| `capabilities` | `metadata-only` or one or both of `authorized-stream` and `external-browser`, optionally with `seasons` or `language-selection` |
| `permissions` | Empty, or `["network"]` with explicit HTTPS origins |
| `network_origins` | Exact HTTPS origins without paths or wildcards, or an empty list |
| `playback_origins` | Exact approved playback origins. Browser targets require HTTPS. Native MP4 and HLS targets may use HTTP or HTTPS. |
| `entry_point` | A package-root JavaScript filename such as `provider.js` |

Installation accepts a local directory and copies only the manifest, entry point, and optional README. File links and oversized files are rejected. An installation starts disabled. Approval is bound to the manifest and entry bytes. Changing either invalidates approval. Run `aniloom providers --help` for management commands. Repository packages follow the same approval rules.

For a local trial, run `aniloom providers add ./examples/providers/synthetic`, review `aniloom providers info synthetic`, then run `aniloom providers enable synthetic --approve`. The sample intentionally requests no network access. To add a GET endpoint to your own provider, declare `"permissions": ["network"]` and list its exact HTTPS origin in `network_origins` before using `host.get`. Playback origins are approved independently.

## JavaScript operations

Export these functions as top-level declarations. Each call starts with a fresh runtime. Optional `initialize()` runs before the requested operation and can set up in-memory state for that call.

| Operation | Return value |
| --- | --- |
| `search(query)` | Array of titles with `id`, `title`, and optional `format`, `anilist_id`, `episode_count`, or `url` |
| `details(id)` | One title, with the requested ID |
| `episodes(query)` | Array of `{id, number, title}`; numbers are positive |
| `resolve(query, episodeID)` | `{type, target}` with `external-url` or `authorized-stream` |
| `seasons(id)` | Optional array of `{id, title, languages}` |
| `health()` | Optional boolean |

Episode queries use `anime_id`, `season_id`, and `language`. Metadata-only packages can omit episode and playback functions. Functions return synchronous JSON-compatible results. Throw an error to report a failed operation. Worker errors distinguish initialization, unsupported operations, execution, timeouts, and invalid responses. See the [working synthetic example](../examples/providers/synthetic/).

## Runtime and permissions

Install packages from a source you trust. Approval binds the manifest and script bytes and is rechecked before each operation. Edits require approval again. Disabling a package revokes approval. Use `providers priority ID NUMBER` for external providers. Higher values come first, and built-ins have priority zero.

On Linux, provider execution requires Bubblewrap (`bwrap`) and working unprivileged namespaces. AniLoom runs each operation in a disposable sandbox with private mount, PID, and network namespaces, dropped capabilities, and nested user namespaces disabled. The worker sees the AniLoom executable and read-only system libraries. It receives a stripped environment and has no host home directory, application data, or shell mount. The worker has a 256 MiB Linux data-segment limit, a three-second CPU limit and wall deadline, and bounded IPC. Resource limits apply per worker. AniLoom also closes the worker with the parent process.

These protections reduce exposure and are not a guarantee against engine or kernel vulnerabilities. On Windows and macOS, explicitly reviewed local packages use subprocess isolation with a soft memory target. Repository packages require Linux isolation and cannot run on those platforms. `aniloom providers doctor` reports the effective isolation level.

With the network permission, `host.get(url)` makes up to four brokered HTTPS GETs per operation and returns up to 256 KiB of response text per request. Each redirect must stay within approved exact origins. The broker checks resolved addresses and dials the checked IP. Local and private addresses, ambient proxies, cookies, and credentials are excluded.

### Playback

External browser launches are user initiated. AniLoom checks the initial HTTPS URL and public address. The browser handles subsequent navigation and its session.

External native playback supports progressive MP4 and clear HLS via a disposable loopback relay. Playlist variants, audio and subtitle renditions, initialization maps, and media segments receive opaque relay paths. The relay checks every origin and redirect, pins checked public addresses, blocks credential headers, and bounds requests, response sizes, and session resources. MPV receives only the loopback URL. Its configuration, scripts, automatic external files, and non-HTTP media protocols are disabled for these launches.

HLS supports MPEG-TS and fragmented MP4 segments, WebVTT subtitles, byte ranges, and refreshed media playlists. The parser accepts an explicit subset of tags. Encrypted playlists, low-latency parts, variable substitution, arbitrary headers, DASH, and unsupported segment formats are rejected. DASH needs a separate XML parser and representation, template, and range validation, so it remains deferred. Use `watch --dry-run` to inspect a target without playback.


## Remote repositories

A repository is a static HTTPS JSON index. Version 1 contains `id`, `name`, `version: 1`, and a `providers` array. Each entry contains `id`, `name`, `description`, `version`, `sdk_version`, `author`, `permissions`, `package_url`, and a hex SHA-256 checksum. Package URLs and their redirects stay on the repository's HTTPS origin. The [example index and ZIP](../examples/providers/repository/) are local fixtures.

```sh
aniloom providers repos add https://providers.example.test/index.json
aniloom providers repos list
aniloom providers search "Paper Moon"
aniloom providers install example/synthetic
aniloom providers info synthetic
aniloom providers enable synthetic --approve
aniloom providers repos refresh
aniloom providers update synthetic
aniloom providers repos remove example
```

The fixture directory can be hosted unchanged on a static HTTPS site such as GitHub Pages. Keep both files under the same origin. No AniLoom repository is configured by default. Replace the example URL with an index you explicitly trust. A checksum establishes integrity against that index. It does not authenticate the publisher independently. Downloads and archive entries are bounded. The ZIP must contain exactly the root manifest and declared script plus an optional README, with regular files only. Installation validates and saves a disabled package without executing any code. Review the installed permissions and origins before enabling.

On Linux, validated updates exchange package directories atomically. A failed download or validation leaves the installed version and its approval intact. A changed package starts disabled and requires renewed approval. Repositories refresh only on request. Removing a repository removes its index and update source. Installed packages and their approvals are managed separately.

## Experimental Stremio addons

Configure an addon over HTTPS and explicitly approve its playback origins. Addons are data-only HTTP providers in the normal registry and do not execute JavaScript. Removing the entry revokes its local approval. An addon can change its catalog without changing its network permissions.

```sh
aniloom providers addons add demo https://addon.example.test/manifest.json https://example.com --approve
aniloom providers addons list
aniloom search --provider stremio-demo "Synthetic Orbit"
aniloom providers addons remove demo
```

The adapter supports manifest, catalog, metadata, and stream resources for movie, series, and anime types. It keeps IMDb and custom IDs scoped to their provider and uses advertised catalog search. The TUI lets you choose among compatible streams and explains blocked choices. Stream names and descriptions come from the addon. A resolution label is recognized when the addon supplies one, and it influences the initial selection. Audio and subtitle preferences are applied by MPV for native playback; they do not imply the tracks exist in an addon stream.

Use `aniloom watch "Synthetic Orbit" --provider stremio-demo --list-streams` to inspect numbered options in the CLI and `--stream N` to choose one. Without a number, AniLoom uses the preferred advertised resolution when available, then addon order. Supported targets are HTTPS browser links and guarded HTTP(S) MP4 or HLS. Torrent and P2P transports, addon proxy headers, authenticated addon URLs, and DRM are unsupported. The [synthetic addon fixture](../examples/providers/stremio/) uses fictional data. [Stremio stream specification](https://stremio.github.io/stremio-addon-sdk/api/responses/stream.html).
