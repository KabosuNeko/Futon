# internal/tui

## Image Rendering

`imgrender.New()` makes a first pick from the environment; `imgrender.Detect` replaces it once the terminal has answered `tea.RequestImageSupport` (rules: SPEC FR-G1, FR-G6, FR-G7). The search screen holds the renderer in use, and each new reader gets it.

- `FUTON_RENDERER=kitty|sixel` overrides both.
- `TMUX` leaks into terminal windows opened from a pane, so tmux also needs a `tmux*`/`screen*` `TERM`.
- Bubble Tea reports half blocks for terminals it cannot place images in, although some draw Kitty graphics (Warp): names known to `New()` and the raw reply to the Kitty query are used too.
- `imgrender.None` stands for a terminal without images; its `Reason` is shown to the user.
- Inside tmux an image is deleted by its own ID only: other panes may show images too.

Every Kitty graphics command carries `q=2` so the terminal sends no replies into the input stream. The reader uses ANSI cursor positioning and explicit clear sequences (`\x1b_Ga=d,q=2;\x1b\\` and `\x1b[H\x1b[2J`). Avoid introducing normal `\n` scrolling in reader output. Reader frames go out through `paintFrame` (one synchronized update, mode 2026); `frameContent` returns "" to keep the previous page up while a downloaded one renders; `paintCmd` draws a Sixel page over the previous one instead of clearing the screen (see FR-G5: Konsole drops an image when any cell of it is erased).

## Image Cache

`ReaderModel` keeps an in-memory LRU cache of rendered images (`imageCache`) keyed by page index, capped at 20 entries. It is reset on every new chapter to avoid memory leaks.

## Concurrency

- Keep UI concurrency inside `tea.Cmd` functions; do not block `Update`.
- Downloads of the open chapter use the reader's `ctx`, cancelled when the chapter is left; exports and `ctrl+d` must not use it.
- History writes are debounced (2s) and flushed via `tea.Cmd`; `DeleteHistory` delegates to `FlushHistory` for persistence.

## UI Conventions

- Slash commands on the search screen: `/fav`, `/his`, `/feed`, `/filter` (`/f`), `/lang vi|en`, `/src`, `/update` (check only; installing is `futon update` on the CLI).
- `tab` cycles feed → favorites → history → sources → filters and back; `shift+tab` cycles backward.
- `esc` in `/fav`, `/his`, or `/src` returns to the search screen.
- `ctrl+d` in `/fav` removes a favorite; `ctrl+d` in `/his` removes a history entry.
- `ctrl+h` in the reader toggles the footer/hint row.
- `ctrl+e` exports the focused/current chapter to CBZ; `ctrl+a` in the chapter list exports every chapter (`esc` cancels it).
- `r` in the reader retries a page, or the page list, that failed to load. A number and `enter` go to a page.
- Search-screen tabs are one `searchView` enum (`m.view`); switch tabs through `switchView`, not by setting fields by hand.
- Views must not do I/O: screens get their size from the router (`WindowSizeMsg`, propagated to newly created screens) and cached state; mouse rows come from the same layout code that renders the view.
- `g`/`home` and `G`/`end` jump to the first/last chapter.
- `h`/`l` for page navigation are **only** active in Reader mode (not caught by other screens).
- `shift+↓`/`shift+↑` (or `j`/`k`) in Reader mode jump to the next/previous chapter in both modes; `w` toggles webtoon mode, where plain `↑`/`↓`/`space` scroll.
- `q` is **not** a keybinding anywhere — use `ctrl+c` to quit, `esc` to go back.
- The search screen shows the focused manga's cover in the preview pane (painted out-of-band with `tea.Raw`, see `search_cover.go`); there are no covers in the list itself.
- When in `/fav`, `/his`, or `/src`, typing filters the list in real-time (case-insensitive substring match).
- UI text is mixed Vietnamese and English; preserve existing wording unless asked to change it.
