# Build options

Go 1.27.5 or later is required. Use a C compiler for SQLite tracking. SQLite is compiled into the CGO build.

```sh
CGO_ENABLED=1 go build -o aniloom ./cmd/aniloom
CGO_ENABLED=0 go build -o aniloom ./cmd/aniloom
```

The portable build includes discovery and playback. SQLite history and legacy episode resume need CGO. The build scripts in [build/](../build/) produce Linux, macOS, and Windows executables. The manual release workflow checks portable builds. `aniloom --version` reports whether the binary includes SQLite.

Install MPV separately for local playback. Set `ANILOOM_MPV_CONFIG` to override the legacy player config if needed.
