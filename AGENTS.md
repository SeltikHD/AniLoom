# AniLoom development

- Write source, comments, commits, documentation, config examples, and default UI in English. Maintain the Brazilian Portuguese UI translations when editing localized copy.
- Prefer existing implementations and targeted file inspection. Keep changes and reports concise. Use `rg` when indexed code exploration is unavailable.
- Format changed Go files with `gofmt`. Run affected packages or targeted tests and verify `go build ./cmd/aniloom`. Use mocked services or synthetic media for provider tests.
- Keep provider code behind the provider contract. Declare capabilities and permissions, honor context cancellation, and return typed playback targets. Open official web playback in the user's browser. Keep providers with unverified distribution rights out of default discovery.
- Validate packages without execution. Review permission changes and require explicit approval. External code must have no implicit filesystem, shell, environment, credential, or network access. Enforce approved origins and runtime limits before enabling execution.
- Keep AniLoom data separate from upstream data. Preserve upstream copyright and third-party notices. Commit locally when requested and obtain explicit authorization before pushing or publishing.

<!-- SPANNERCG_START -->
If `.spannercg/` exists at the repo root, use `spannercg_explore` or `spannercg explore` before searching or reading code. Skip SpannerCG when there is no index.
<!-- SPANNERCG_END -->

<!-- CODEGRAPH_START -->
If `.codegraph/` exists at the repo root, use `codegraph_explore` or `codegraph explore` before searching or reading code. Skip CodeGraph when there is no index.
<!-- CODEGRAPH_END -->
