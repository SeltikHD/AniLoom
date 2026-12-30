# pkg

> This is a legacy adapter reference. Using these adapters requires `ANILOOM_LEGACY_SOURCES=1`. For installable provider packages, see the provider SDK v1 documentation.

Public Go packages of AniLoom.

- [aniloom](aniloom) is the API for searching sources, listing episodes and
  getting stream URLs. Its reference is in [aniloom/README.md](aniloom/README.md),
  and [docs/LIBRARY_USAGE.md](../docs/LIBRARY_USAGE.md) walks through it.
- [aniloom/examples](aniloom/examples) has complete programs.

Everything under `internal/` is private to AniLoom and can change without
notice. Only the packages here are meant to be imported by other projects.
