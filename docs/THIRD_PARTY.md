# Attribution and dependency notices

AniLoom is derived from [GoAnime](https://github.com/alvarorichard/GoAnime) by Krone and its contributors, initially based on upstream commit `540152bd`. The upstream MIT notice is preserved in [LICENSE](../LICENSE).

- GoAnime Glyphs is derived from Adobe Noto Sans Mono CJK JP and remains under the [SIL Open Font License 1.1](../internal/tui/fonts/OFL.txt).
- The Windows build carries the upstream [Windows Terminal portable payload](../internal/tui/assets/README.md). Its archive contains Microsoft's notices.
- The legacy helper profile retains the [cfsolve license](../internal/scraper/cfsolver/profile/LICENSE-cfsolve).
- The default build excludes `github.com/tr1xem/go-discordrpc` (GPLv3). The optional `legacy_discord` tag links it. That configuration requires a separate distribution review and an application ID supplied via `ANILOOM_DISCORD_APP_ID`.
- On Windows, the font integration uses `github.com/zzl/go-win32api` (MPL 2.0). Keep its license and make the applicable covered source available when distributing affected builds.
- Go modules are pinned in [go.mod](../go.mod). Include applicable dependency copyright, license, and NOTICE files, plus the bundled font notice, when preparing binary distributions. The alpha packaging script includes Go and dependency notices for the selected target. The Windows archive also includes the bundled Windows Terminal notice. Alpha archives include SHA-256 sidecars and are unsigned.

MPV is installed separately by the user. Packaging a player, FFmpeg, or other executable later requires a review of the exact distributed build and its notices and source obligations.
