# internal/api

## Providers

- `/src` opens a checklist of providers with `[X]`/`[ ]` toggles.
- Arrow keys move cursor, `space` toggles the focused provider, `esc` closes the list.
- All providers are checked by default (searches all sources via `api.SearchAll`).
- Only checked providers are searched; if none are checked, an error is shown.
- Toggle state is persisted to `userdata.json` and restored on next launch.
- Typing in `/src` mode filters the provider list (case-insensitive substring).
- Provider interface: `Name`, `Search`, `FetchLatest`, `Filter`, `FetchChapters`, `FetchPages`; every method takes a `context.Context` first.
- `fanOut` in `aggregate.go` uses `sync.WaitGroup` + `sync.Mutex` for concurrent requests; the search screen cancels the previous request's context when it starts a new one.
- Genre slugs live in one table per provider, ordered like `api.FilterGenres` (test-enforced). Never fall back to another list on a provider error; return the error.
- Titles are standardized to `Name (source)` format in all search modes.
- Text from sources is untrusted: `api.CleanText` strips control characters where it enters (`fanOut` for manga lists, `fetchChaptersCmd` for chapters) and where the reader writes raw to the terminal (flash, centered messages). A title must never reach `tea.Raw` unfiltered: an ESC in it becomes a terminal command (e.g. OSC 52 rewrites the clipboard).

## External APIs

- MangaDex: `api.mangadex.org`
- TruyenQQ: `truyenqqko.com` (fallback mirror `truyenggvn.com`, a.k.a. TruyenGG)
- BaoTangTruyen: `baotangtruyen.vip`
- CuuTruyen: `cuutruyen.moe`
- API requests default to `User-Agent: Futon-App/1.0`; the HTML providers send a full browser UA to bypass bot detection.

## Image Downloads

- MangaDex image requests (pages and covers) use `User-Agent: Futon-App/1.0 (https://github.com/KabosuNeko/Futon)` (a browser UA gets a bot challenge page) and **no** `Referer` header on pages to avoid placeholder responses.
- Providers declare image headers by implementing the optional `coverReferer`, `pageReferer(chapterID)` and `imageUserAgent` methods (see `images.go`); never switch on provider names. They also implement `lookupCover(ctx, mangaID)`, which finds the cover of a favorite/history entry saved without one (`api.LookupCover`). Chapter IDs may be paths, so the page Referer is built from the current mirror.
- The reader lists pages with `api.ReaderPages` and downloads them with `api.DownloadReaderPage`: a source with reduced images (`readerPager`, MangaDex data-saver) serves those there, and originals through `FetchPages`. Anything that is saved to disk uses `FetchPages`. MangaDex@Home downloads are reported through the optional `imageReporter`.
- Reader downloads and CBZ export share `api.DownloadPage` / `api.DownloadChapterPages`, so both paths send the same headers and the same retry policy (3 attempts on network errors, 5xx, 429).

## Fixing or adding a provider

1. Reproduce: `FUTON_LIVE_EXPORT=1 go test ./internal/export -run 'TestLiveProviderExports/<Name>' -v -timeout 10m`. A skip is not a pass: it means the source was unavailable or listed nothing.
2. Compare the live response with the selectors or types in `<provider>.go`. Changed markup is a selector fix; a moved domain is the base URL constant.
3. Put the new markup or JSON in a regression test in `<provider>_test.go` before changing the parser.
4. New provider only: implement `MangaProvider` plus the optional methods in `images.go`, keep its genre table in `FilterGenres` order, and register it in `internal/tui/app.go`, `internal/export/live_test.go` and the provider tables in `filter_test.go` and `images_test.go`.
5. Renamed or merged source: saved favorites and history need a `storage.MigrateEntries` fix.
6. Update the source list in `SPEC.md`, then run `go test -race ./...` and step 1 again.
