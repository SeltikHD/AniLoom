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
| `playback_origins` | Exact approved playback origins. Browser targets require HTTPS. Native MP4 targets may use HTTP or HTTPS. |
| `entry_point` | A package-root JavaScript filename such as `provider.js` |

Installation accepts a local directory and copies only the manifest, entry point, and optional README. File links and oversized files are rejected. An installation starts disabled. Approval is bound to the manifest and entry bytes. Changing either invalidates approval. Run `aniloom providers --help` for management commands. Repository packages follow the same approval rules.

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

External native playback supports progressive MP4 via a disposable loopback relay. The relay accepts single byte ranges, enforces approved origins on each redirect, rejects private addresses and HTTPS downgrades, and caps response headers and size. The player receives only the loopback URL. AniLoom disables MPV configuration, scripts, automatic external files, and media references for these launches. HLS, DASH, playlists, arbitrary headers, and other containers are unsupported. Use `watch --dry-run` to inspect a resolved target without launching playback.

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

Replace the example URL with an HTTPS index you explicitly trust. A checksum establishes integrity against that index. It does not authenticate the publisher independently. Downloads and archive entries are bounded. The ZIP must contain exactly the root manifest and declared script plus an optional README, with regular files only. Installation validates and saves a disabled package without executing any code. Review the installed permissions and origins before enabling.

On Linux, validated updates exchange package directories atomically. A failed download or validation leaves the installed version and its approval intact. A changed package starts disabled and requires renewed approval. Repositories refresh only on request. Removing a repository removes its index and update source. Installed packages and their approvals are managed separately.

## Stremio compatibility

The Stremio protocol provides a manifest, searchable catalogs when advertised, metadata with video IDs, and a stream resource keyed by video ID. AniLoom could map catalog and metadata responses to discovery and preserve addon IDs as provider-scoped identifiers. IMDb and custom IDs need an explicit AniList mapping before results can be grouped reliably. [Official protocol](https://stremio.github.io/stremio-addon-sdk/protocol.html), [manifest format](https://stremio.github.io/stremio-addon-sdk/api/responses/manifest.html).

A narrow adapter for authorized HTTPS browser links and progressive MP4 is feasible. General compatibility is deferred because stream objects may carry torrents, headers, and service-specific URLs, while catalog manifests do not declare every downstream playback origin. An adapter would need explicit origin approval and filtering of unsupported stream types before handing targets to AniLoom. [Stream object specification](https://stremio.github.io/stremio-addon-sdk/api/responses/stream.html).
