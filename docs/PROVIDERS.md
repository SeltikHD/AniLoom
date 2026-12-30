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
| `playback_origins` | Exact HTTPS origins approved for resolved playback targets. Browser playback and stream resolution require a matching origin. |
| `entry_point` | A package-root JavaScript filename such as `provider.js` |

Installation accepts a local directory and copies only the manifest, entry point, and optional README. File links and oversized files are rejected. An installation starts disabled. Approval is bound to the manifest and entry bytes. Changing either invalidates approval. Run `aniloom providers --help` for management commands. Remote packages and in-place updates are deferred.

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

Packages run in disposable Goja subprocesses with a stripped environment, no module loader, no source maps, no shell or file API, a three-second operation deadline, a call stack limit, capped input and output, and a soft Go memory target. These limits protect responsiveness. The subprocess still runs with the user's OS permissions and there is no hard memory cap or OS-level sandbox. Remote package installation and updates are unavailable.

With the network permission, `host.get(url)` makes up to four synchronous HTTPS GETs per operation and returns response text, up to 256 KiB per response. Each redirect must use an approved exact origin. The HTTP client resolves and checks addresses before dialing the checked IP, rejects local and private destinations, and uses no ambient proxy, cookies, or credentials.

External browser launches are user initiated. AniLoom checks the initial URL and public address; the browser handles navigation and its own session. Direct stream targets from external providers can be resolved with `watch --dry-run`. Native launch for external streams requires a future guarded media transport. Local file playback is reserved for built-ins.
