# AGENTS.md — Futon

Compact guidance for working in this repository.

## Documentation

Read only what the task needs; do not load docs speculatively.

- `SPEC.md` — product requirements, scope boundaries, keybindings, Definition of Done. Change behavior → update SPEC first (spec-first).
- `README.md` — user-facing usage, install, keybindings, terminal compatibility.

## Project

Futon is a terminal manga reader. It searches multiple manga sources, lists chapters, and renders pages inline using Kitty graphics or Sixel.

- Language: Go ≥ 1.26 (go.mod minimum; CI tests 1.26 and latest stable, releases build with stable)
- Module: `github.com/KabosuNeko/Futon`
- Entrypoint: `cmd/futon/main.go` → `internal/tui.NewAppModel()`
- Build: `go build ./...`
- Run: `go run ./cmd/futon`
- Test: `go test ./...`

## Read before changing

| Changing | Read first |
| --- | --- |
| A provider, HTTP, covers, page downloads | `internal/api/AGENTS.md` |
| Screens, keys, image rendering, `tea.Cmd` code | `internal/tui/AGENTS.md` |
| Favorites, history, config or download paths | `internal/storage/AGENTS.md` |

Text from sources is untrusted everywhere: it must pass `api.CleanText` before it reaches the terminal.

## Architecture

```
cmd/futon/main.go    # entrypoint: starts the Bubble Tea program
internal/
  models/            # domain structs only: Manga, Chapter
  api/               # manga sources; no UI dependencies
    provider.go      # MangaProvider interface, FilterOptions, FilterGenres, shared parsing helpers
    http.go          # httpGet/httpDo: timeout, retry with backoff, context cancellation
    aggregate.go     # SearchAll/LatestAll/FilterAll: fan out over providers, stream Snapshots on a channel
    images.go        # FetchCover, LookupCover, DownloadPage, DownloadChapterPages; per-provider image headers
    mangadex.go      # MangaDex provider + its API response types
    truyenqq.go      # TruyenQQ provider (TruyenGG is its fallback mirror)
    baotangtruyen.go # BaoTangTruyen provider
    cuutruyen.go     # CuuTruyen (cuutruyen.moe) provider, incl. password gate
  storage/           # local JSON persistence; no UI dependencies
    userdata.go      # favorites, source toggles, /lang; migrateOldData
    history.go       # per-manga reading history with debounced flush
    migrate.go       # MigrateEntries: rename merged sources / rewrite saved IDs
  export/            # CBZ packaging only (no network): ComicInfo.xml, filenames, image format
    cbz.go
  updater/           # GitHub release check + install.sh invocation
    updater.go
  tui/               # Bubble Tea screens; the only package that knows about tea.Cmd/tea.Msg
    app.go           # router: search → chapters → reader; source merges/migration at startup
    provider_cmds.go # tea wrappers around api: result stream (resultsMsg), chapters, pages
    storage_cmds.go  # tea wrappers around storage (history save/flush/delete, favorites/history loads)
    search.go        # SearchModel, constructor, Init, Update dispatch, list filtering
    search_keys.go   # keyboard + mouse input, tab switching (switchView), slash commands
    search_msgs.go   # search message handling (saved lists, results, covers, typed text)
    search_results.go # latest/filter/search requests, paging, merge, debounce
    search_sources.go # source toggles and their persistence
    search_cover.go  # preview cover: cache, debounce, fetch, out-of-band paint
    search_layout.go # pane sizes, viewport, list rows for mouse hit-testing
    search_view.go   # search screen rendering
    chapter.go       # ChapterListModel, Init, Update
    chapter_export.go # ctrl+e chapter / ctrl+a whole-series CBZ export (streamed progress, cancel)
    chapter_view.go  # chapter list view, viewport, history restore, quick jump
    reader.go        # ReaderModel, New, Init, Update dispatcher
    reader_keys.go   # reader key handling (navigation, retry, save, export, quit)
    reader_msgs.go   # reader message handling (images, downloads, render, preload)
    reader_cache.go  # LRU image cache helpers
    reader_navigation.go  # chapter/page navigation and preload state helpers
    reader_view.go   # reader view, image layout and the width-fitting footer
    reader_webtoon.go # webtoon (fit-width) mode: scaled page, scroll window
    reader_download.go    # image download/render/save commands
    flash.go         # flash message helper
    styles.go        # lipgloss styles shared by the screens
    *_test.go        # tests, named after the file they cover
    imgrender/       # Kitty / Sixel renderer selection
```

Dependency direction: `tui` → `api`, `storage`, `export`, `updater`, `imgrender`; `api` → `models`. Keep `api`, `storage` and `export` free of Bubble Tea: they return plain data (or a channel), and `tui` wraps them in commands.

Navigation between screens uses custom `tea.Msg` types defined in `internal/tui/app.go`: `ViewMangaMsg`, `ViewChapterMsg`, `BackToSearchMsg`, `BackToChaptersMsg`.

## Testing

- Add regression tests for observable behavior before refactoring TUI/storage code.
- Run `go test ./...` and `go test -race ./...` before declaring changes complete.
- Live provider export smoke test (opt-in, hits the network): `FUTON_LIVE_EXPORT=1 go test ./internal/export -run TestLiveProviderExports -v -timeout 10m`.
