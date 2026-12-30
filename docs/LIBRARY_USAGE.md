# Using AniLoom as a library

> This is a legacy adapter reference. Using these adapters requires `ANILOOM_LEGACY_SOURCES=1`. For installable provider packages, see the provider SDK v1 documentation.

The `pkg/aniloom` package exposes AniLoom's search and scraping code to other
Go programs. It uses the same source registry as the command-line tool, so it
searches the same sources and honours the same environment variables, such as
`ANILOOM_ENABLED_SOURCES` and `ANILOOM_DISABLED_SOURCES`.

This guide walks through a search, an episode list and a stream URL. The
methods and types are listed in [pkg/aniloom/README.md](../pkg/aniloom/README.md),
and [pkg/aniloom/examples](../pkg/aniloom/examples) has complete programs.

## Current limits

- Search covers every enabled source.
- Episode lists and stream URLs are available for the anime sources
  (AnimeFire, Goyabu, HiAnime, Miruro, AnimesDigital, AnimeDrive, AnimesROLL,
  AnimesFHD) and for
  StartFlix (`Source.SupportsEpisodes()`). StartFlix is a movie and series
  catalogue: use `GetSeasons` and `GetSeasonEpisodes` for its series, and pass
  `StreamOptions.Audio` for the audio. TopCine, Pobreflix and Pomfy can only be
  searched for now; asking them for episodes or a stream returns
  `aniloom.ErrEpisodesUnsupported`. A result whose `Source` name is unknown
  makes `GetEpisodeStreamURL` return an `unknown source` error.
- Goyabu is off by default; enable it with `ANILOOM_ENABLED_SOURCES=Goyabu`.
  Pointing a call at a disabled source returns no results.
- `StreamOptions.Quality` and `Mode` are accepted but not applied yet: the
  stream comes back in the source's default quality. `Audio` is applied for
  catalogue sources.

## Installation

The module requires Go 1.27.5 or later. Add a local replacement to the consumer's `go.mod` while the module identity is temporary:

```go
require github.com/SeltikHD/AniLoom v0.0.0
replace github.com/SeltikHD/AniLoom => ../AniLoom
```

Adjust the replacement to point to your checkout.

## Searching

```go
package main

import (
    "fmt"
    "log"

    "github.com/SeltikHD/AniLoom/pkg/aniloom"
)

func main() {
    client := aniloom.NewClient()

    results, err := client.SearchAnime("One Piece", nil)
    if err != nil {
        log.Fatal(err)
    }

    for _, anime := range results {
        fmt.Printf("%s [%s]\n", anime.Name, anime.Source)
    }
}
```

Passing `nil` searches every enabled source. Result names carry a language tag
such as `[English]` or `[PT-BR]`, and `Source` holds the name of the source the
result came from.

To search one source only, pass it (here AnimeFire; `types.Sources()` lists them all):

```go
import "github.com/SeltikHD/AniLoom/pkg/aniloom/types"

source := types.SourceAnimeFire
results, err := client.SearchAnime("One Piece", &source)
```

## Listing episodes

```go
anime := results[0]

episodes, err := client.GetAnimeEpisodes(anime.URL, types.SourceAnimeFire)
if err != nil {
    log.Fatal(err)
}

for _, ep := range episodes {
    fmt.Println("Episode", ep.Number)
}
```

`Title`, `SkipTimes` and the other metadata fields are filled in only when the
source provides them, so check pointer fields for `nil` before using them.

## Getting a stream URL

```go
streamURL, metadata, err := client.GetEpisodeStreamURL(anime, episodes[0], nil)
if err != nil {
    log.Fatal(err)
}

fmt.Println(streamURL)
fmt.Println(metadata["source"]) // "animefire"
```

Stream URLs expire, so request a new one shortly before playing. AnimeFire's
video host refuses a request without a `User-Agent`; mpv sends one, so the URL
plays as is:

```bash
mpv "<stream URL>"
```

An episode whose video the host no longer has returns an error ending in
`the source has no file for this episode` instead of a URL that cannot play.

## Running the examples

```bash
go run ./pkg/aniloom/examples/search
go run ./pkg/aniloom/examples/source_specific
go run ./pkg/aniloom/examples/series
go run ./pkg/aniloom/examples/episodes
go run ./pkg/aniloom/examples/stream
```

The examples contact the real sites, so they fail when a source is down.

## Tests

```bash
go test -short ./pkg/aniloom/...
```

## Contributing to the library

Keep the API small and backward compatible: other projects depend on it.
New `types.Source` values are only ever appended, so existing values keep
their meaning. New behavior needs tests, and this guide and
[pkg/aniloom/README.md](../pkg/aniloom/README.md) need to be updated with it.
