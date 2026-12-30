# Provider SDK v1 package format

Run 01 implements package validation, installation, inventory, and approval. JavaScript execution is deferred. The Go provider contract is defined in [internal/provider/provider.go](../internal/provider/provider.go).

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
| `entry_point` | A package-root JavaScript filename such as `provider.js` |

Installation accepts a local directory and copies only the manifest, entry point, and optional README. File links and oversized files are rejected. An installation starts disabled. Approval is bound to the manifest and entry bytes. Changing either invalidates approval. Run `aniloom providers --help` for management commands. Remote packages and in-place updates are deferred.

## Runtime boundary

The host will adapt provider operations to the Go contract for metadata, search, details, episodes, typed playback, and optional seasons and health checks. Content IDs are scoped to their provider. Local filesystem playback is reserved for trusted built-ins.

Goja is a candidate because it avoids native plugin ABI requirements and supports interrupting JavaScript. A VM interrupt alone does not bound memory or isolate the host process. Before shipping execution, evaluate an isolated worker with memory and time limits, capped messages, cancellation, and a host-controlled HTTP API. Validate exact origins on redirects, guard resolved destinations, and cap response sizes. Keep packages away from environment variables, credentials, shell commands, arbitrary files, and other providers' data. The example's JavaScript functions are illustrative until that boundary is implemented.
