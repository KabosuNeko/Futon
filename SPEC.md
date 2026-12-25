# SPEC — Futon

Terminal manga reader written in **Go** + **Bubble Tea**, rendering images directly in the terminal via **Kitty Graphics Protocol** or **Sixel**.

> This document defines Futon's product requirements and scope boundaries.
> Any behavior change must be reflected here before merge.
> See also: `AGENTS.md` (architecture).

---

## 1. Overview

Futon is a terminal manga reader: multi-source search, chapter browsing, inline image reading via Kitty or Sixel, favorites/history, and page download. Usage lives in `README.md`.

## 2. Goals

- **Read manga in the terminal** with an experience on par with web readers: image rendering, smooth page flipping, continuous chapter switching without waiting.
- **Multi-source**: a manga can be found across multiple sources; results are merged and labeled with their source.
- **Zero-friction resume**: reopening a manga returns to the exact chapter and page you were reading.
- **Self-update**: new releases are detected inside the app (startup banner, `/update`) and installed with `futon update` on the command line (it may ask for sudo, which does not belong inside the TUI).
- **Vim-style navigation** for keyboard-centric users.

## 3. Non-Goals (Out of scope)

- Continuous-scroll manga reading (infinite scroll) — page-by-page reading only.
- Windows support (build targets are Linux + macOS only; Windows code merely compiles, it does not run).
- Offline library management (reading downloaded chapters inside Futon; exported CBZ files are read with other apps).
- Manual bulk page downloads (only 1 page per `ctrl+d`; CBZ export is per chapter or whole series, not arbitrary page selection).
- User accounts, cloud sync, follow/notifications.
- Comments, ratings, in-app reviews.

## 4. Functional Requirements

### 4.1 Search

- **FR-S1**: Typing at least 3 bytes (UTF-8, surrounding spaces not counted) on the search screen triggers a search after a **300ms debounce**; shorter input does not. That is 3 plain Latin letters, fewer with Vietnamese marks ("đà"; 2-3 bytes each), or a single Chinese, Japanese or Korean character, so short titles in those scripts are found while typing.
- **FR-S2**: Search runs **concurrently across all enabled providers** (1 goroutine per provider); each source's results stream back as soon as it finishes, and a final snapshot marks completion. Starting a new search/feed/filter request **cancels** the in-flight one (its HTTP requests and retries stop).
- **FR-S3**: Each source's results carry a `Provider` and the title is rewritten to `"Title (sourcename)"` (lowercase source name).
- **FR-S4**: If one provider fails, results from the other providers are still returned (partial success); errors are joined into a single message with `"; "` and a per-provider warning line shows which sources failed while still displaying successful results.
- **FR-S5**: If **no source is enabled**, every search action shows the error "Chọn ít nhất một nguồn trong /src".
- **FR-S6**: Input starting with `/` resets previous results and does not search (reserved for slash commands).
- **FR-S7**: Stale search results are discarded if the query has changed (stale-response guard). The same holds for chapter lists and page lists of a manga or chapter that is no longer open. The feed keeps loading behind the other screens and never moves the cursor of another tab.
- **FR-S8**: Until the first results arrive, searches show the active providers (e.g. "Đang tìm trên MangaDex, TruyenQQ...") and the initial feed shows its loading text; partial results appear as each source completes; after completion a subtle warning lists the failed providers plus a healthy/total source count.
- **FR-S9**: Provider HTTP calls have a **10s timeout** and retry up to **2 times** on network errors or 5xx responses with incremental backoff. An HTTP 429 is retried **once**, after the wait the server asks for (`Retry-After` seconds or the Unix time in `X-RateLimit-Retry-After`; 2s when it names none); a wait over 10s is reported instead. In searches, feeds and filters each source has **12s in total**, retries included, so a source that hangs cannot hold back the next page; it is listed as failed and the pages it already returned are kept.
- **FR-S10**: The latest feed and filter results are **paged**: moving the cursor onto the last item loads the next page and appends it below (titles already listed are skipped); an empty page ends paging. When every source fails the page, `↓` or the mouse wheel on the last item asks for it again; nothing is retried by itself. Search results are not paged.
- **FR-S12**: The result list shows **one row per result**, `Title (source)`: the same manga on two sources is two rows, and `enter` opens the row under the cursor.
- **FR-S14**: Search results are listed as sources answer; once every source is done they are put in a fixed order: titles equal to the query, then titles starting with it, then titles containing it (shorter first; case and punctuation are ignored), then the rest, each group in source order. The cursor stays on the manga it was moved to. Feed and filter lists are not re-ordered.
- **FR-S13**: Changing the query clears the old results at once, so `enter` never opens a title of the previous query; adding only spaces keeps them. The feed is never left blank: emptying the input, running `/lang` or `/update`, or coming back from a favorite opened with `/fav` loads the latest list again.
- **FR-S11**: Provider errors are never masked: a failing filter request surfaces as that provider's error instead of silently falling back to the latest list, and a latest-updates page that parses to nothing is an error (the site markup changed).

#### Per-provider limits
- **MangaDex**: search is **paginated** — `limit=100` per request, at most **3 pages (300 results)**; a broad query would otherwise walk thousands of titles, trip the rate limit, and hit the API's `offset+limit ≤ 10000` cap. If a later page fails, the pages already fetched are kept. Search, latest and filter lists only include titles with chapters in the `/lang` language (`availableTranslatedLanguage[]`). The latest feed lists the titles of the newest chapters in that language (`/chapter` by `readableAt`, 50 chapters per page), not the titles whose details were edited last. Title priority `vi` → `en` → `ja-ro` → any language, fallback "Không rõ tiêu đề". The **reader** shows the source's reduced images (`data-saver`, about 1080px wide, roughly a tenth of the size); `ctrl+d` and CBZ export download the **originals**. Image links are only guaranteed for 15 minutes and a MangaDex@Home node can fail, so a page that cannot be downloaded gets fresh links once before it counts as failed. As MangaDex requires of its clients, every image fetched from a MangaDex@Home node is reported to `api.mangadex.network/report` (image URL, success, size, duration, cache hit; nothing about the user), in the background and without retries.
- **TruyenQQ / BaoTangTruyen / CuuTruyen**: HTML scraping, requires a browser UA (Chrome 127) due to bot detection.
- **TruyenQQ**: primary `truyenqqko.com`, mirror `truyenggvn.com` (TruyenGG: same catalog and paths), probed once on first use. Manga and chapter IDs are **paths without host or `.html`**, so they stay valid on either mirror and search/list results of the same manga share one ID; image downloads send the chapter's absolute URL on the current mirror as `Referer` (the CDN returns 403 without it). The site's own banner, which it sometimes puts before the first page, is not a page.
- **CuuTruyen**: `cuutruyen.moe` (a copy of CuuTruyen with unscrambled, lightly compressed images, ~1024px). If the site shows its Livewire password gate, the provider submits the default password `5` and retries; a session cookie keeps it unlocked. IDs are paths; chapters are listed newest-first on the site and reversed.

#### Filter mapping
- Genre slugs per provider are kept in one table per provider, in the order of `api.FilterGenres`; a test enforces equal length.
- **TruyenQQ**: with a genre, `/the-loai/{slug}[/trang-N]` with `status` (0 ongoing, 2 completed) and `sort` (2 updated, 4 most viewed); without a genre, completed → `/truyen-hoan-thanh`, popular → `/top-thang`, rating → `/truyen-yeu-thich`, else latest. Paths never end in `.html` (TruyenQQ's `.html` redirect drops the query; the mirror accepts both).
- **CuuTruyen**: search uses `/tim-kiem?filter[name]=` (the site's `keyword` parameter returns HTTP 500). `/tim-kiem` combines `filter[accept_genres]`, `filter[status]` (site codes: 2 ongoing, 1 completed) and `sort` (`-updated_at`, `-views` for popular and rating, `name` for A–Z).
- A latest/filter page past the end returns an empty list, not an error; only an empty **first** latest page is an error.
- **BaoTangTruyen**: `/tim-truyen[/{slug}]?status=&sort=&page=` combines genre, status and sort (popular → top all-time, rating → most liked; no alphabetical sort).
- **Merged sources**: TruyenGG (and the earlier FoxTruyen) are folded into TruyenQQ: saved source toggles map to TruyenQQ, and on launch TruyenGG favorites/history are re-labelled TruyenQQ with their IDs converted to paths (idempotent; when two history entries collide the most recent wins). FoxTruyen entries are left as they are (different site).
- **Removed sources**: OTruyen was removed (its API returns 404 everywhere). Opening a favorite/history entry from a source that no longer exists shows "Nguồn X không còn được hỗ trợ." instead of opening it with another provider; entries without a provider still use the first source. A saved source list in which no source exists any more enables all sources.

### 4.2 Slash commands

- **FR-C1** `src`: opens the source checklist; `space` toggles each provider on/off; state is **persisted to `userdata.json` immediately** (in a background command; rapid toggles are written in order); `esc` closes it and reloads the feed with the new sources. `enter` does nothing here unless a slash command is typed.
- **FR-C2** `fav`: opens the favorites list (loaded async); `enter` opens a manga; `ctrl+d` removes a favorite.
- **FR-C3** `his`: opens reading history (loaded async); `enter` loads the chapter list and goes **straight into the reader** at the saved chapter and page (staying on the list if that chapter no longer exists; `esc` from the reader returns to the list); `ctrl+d` removes an entry.
- **FR-C4** `lang vi|en`: sets the chapter language for **MangaDex** (default `vi`), persisted to `userdata.json` (`chapter_lang`) and restored on launch; invalid syntax shows "Dùng: /lang vi hoặc /lang en".
- **FR-C5**: In `/fav`, `/his`, or `/src` mode, typing filters the list in real time (case-insensitive, substring) by Title (fav), MangaTitle/ID (his), source name (src).

### 4.3 Favorites

- **FR-F1**: `ctrl+f` on the chapter list adds a manga to favorites; shows flash "Đã thêm ... vào Yêu thích" (2s).
- **FR-F2**: Deduped by (Provider, MangaID) — adding a duplicate is a no-op; the same ID on two providers is two favorites.
- **FR-F3**: Persisted to `~/.config/futon/userdata.json` (`favorites` field).
- **FR-F4**: Favorites and history keep the manga's cover URL, so `/fav` and `/his` show the cover in the preview pane like the feed. An entry saved without one looks it up once from its source when it is focused in `/fav` or `/his` (MangaDex API, or the cover on the manga page) and keeps it. When the preview area moves or disappears, the renderer clears and redraws the whole screen, so neither image leftovers nor holes in the interface remain. The cover always fits its card: it is rendered again when the card changes size (resize, a warning or notice line).

### 4.4 Reading history

- **FR-H1**: Every page flip (`→`/`l`, `←`/`h`) writes history to the RAM cache (does not block the UI).
- **FR-H2**: Disk write is **debounced 2s** from the last save (timer resets on every save).
- **FR-H3**: `esc` in the reader: flushes history immediately (does not wait for debounce). Leaving before the page list has loaded keeps the saved position.
- **FR-H4**: Removing an entry (`ctrl+d` in `/his`) flushes synchronously right away; a failed write is shown.
- **FR-H8**: `ctrl+c` in the reader (or from the router while in the reader): saves + flushes history before quitting (prevents losing the last page position when exiting before the 2s debounce). Every other exit also flushes once the program returns: quitting from another screen, `SIGTERM`, and `SIGHUP` (closing the terminal window), which is caught to quit cleanly.
- **FR-H10**: Several Futon windows share one history file: each flush re-reads it and keeps entries written by the other windows (the newer `updated_at` wins per manga); entries deleted or re-keyed in this window are not brought back, unless another window read them again later. Flushes are serialized, and files are synced to disk before the atomic rename.
- **FR-H5**: The chapter list restores the cursor to the last-read chapter (`restoreHistoryPosition`).
- **FR-H6**: The reader resumes at the correct page when opening a chapter that matches history (via `StartPageIndex=-1`).
- **FR-H7**: History keeps the old Title/ChapterNumber if the new write does not provide them (prevents information loss).
- **FR-H9**: History is keyed by (Provider, MangaID). Entries written before the provider was recorded are still found by MangaID and are re-keyed on the next save.
- **FR-H11**: History remembers every chapter whose last page was shown (`read_chapters`), so skipped chapters stay unread. Entries written before this field existed keep their marks: chapters before their last-read one still count as read, also after reading goes on (`read_before` keeps that chapter's ID). Windows sharing the file combine their read chapters. Deleting an entry forgets them.
- **FR-H12**: `futon continue` opens the most recently read manga at its saved chapter and page; `esc` then goes to its chapter list and to search as usual. Without history it says so and exits with status 1. If the saved chapter is gone, the chapter list opens.

### 4.5 Chapter list

- **FR-L1**: Shows the manga's chapter list ordered from chapter 1 (HTML sources reverse newest-first back to ascending).
- **FR-L2**: **Quick jump** — type a number + `enter` to jump to that chapter; matching is fuzzy in priority: exact `Number` → prefix `Number` → substring `Number` → title contains query; no match → flash "Không tìm thấy chapter X".
- **FR-L3**: `esc` while typing a number clears the input buffer; `esc` with no input returns to search.
- **FR-L4**: HTML providers returning chapters **without a Number** fall back to displaying the Title; that title is also the chapter label passed to the reader, history and file names.
- **FR-L5**: MangaDex chapter feed is filtered by the configured language (`/lang`), auto-paginated 500 chapters per request. External chapters (hosted on another site, no pages) are excluded, and when several groups upload the same chapter only the first is listed. In some titles the numbers restart in each volume: chapters with the same number in different volumes are all listed, volume by volume, and named `Vol. {V} Ch. {N}` in the list, history and file names. In such a title chapters without a volume are listed after the volumes; one that shares its number is named `Vol. none`, since it may be a new chapter or a copy of an old one. Every other chapter keeps its plain number.
- **FR-L6**: Read chapters are marked: dimmed, with a `✓` so the mark does not depend on color. A chapter is read once its last page has been shown (FR-H11). `[Đang đọc]` marks the chapter of the saved position, read or not.

### 4.6 Reader

- **FR-R1**: Page navigation: `→`/`l` next page, `←`/`h` previous page. **Only active in the reader** (not swallowed by other screens).
- **FR-R2**: **Continuous chapter switching**: on the last page, `→` goes to the next chapter; on the first page, `←` goes to the previous chapter — no need to return to the list.
- **FR-R14**: **A page that is still downloading can be left**: `→`/`←` (and clicks) move on from it, also from the first page of a chapter, and the page then on screen is downloaded next. Keys wait only while a downloaded page is being drawn. Scrolling (`↑`/`↓`/`space`, wheel) does wait for the download, so a spinning wheel cannot run through unloaded pages.
- **FR-R15**: **Go to page**: typing a number shows "Đến trang: N", `enter` opens that page and downloads it next; `backspace` edits, `esc` cancels, any other key cancels and does its own job. A number outside the chapter flashes the valid range and stays on the page.
- **FR-R16**: If the page list cannot be loaded, the error screen offers `r` (load it again), `shift+↑`/`shift+↓` or `j`/`k` (other chapter) and `esc`. Chapter keys also work while a chapter is still loading.
- **FR-R17**: Leaving a chapter (`esc`, another chapter, quitting) cancels its downloads and an unfinished preload. A running `ctrl+e` or `ctrl+d` is not cancelled.
- **FR-R10**: **Fast chapter jump**: `shift+↓` or `j` switches to the next chapter from any page; `shift+↑` or `k` to the previous one, in both modes (plain `↑`/`↓` only scroll, in webtoon mode). Both open the target chapter at its first page and use the preloaded next chapter when available.
- **FR-R12**: **Webtoon mode** (`w` toggles, remembered in `userdata.json` as `reader_fit_width` and kept across chapters): pages are scaled to the terminal width, never beyond their native width, and shown through a window of terminal height. `↓`/`space`/wheel-down scroll half a screen; past the bottom they go to the next page (at its top); `↑`/wheel-up scroll back, and above the top go to the previous page **at its bottom**. `←`/`→` still change pages and `shift+↑`/`shift+↓` (or `j`/`k`) chapters. Each page is decoded and scaled once; a scroll only crops and encodes the visible window, and the previous window stays on screen until the new one is ready. The footer shows how far down the page the window is.
- **FR-R13**: The footer never wraps: when the terminal is too narrow, the least important hints are dropped whole (page number, navigation and `esc` are kept). Flash messages are truncated to one row, on every screen.
- **FR-R3**: Chapter preload: being within 3 pages of the end (0-based index `>= total-3`, checked on every page change and when a chapter opens, so resumes and short chapters count) automatically fetches the next chapter + **preloads the first 2 images**; if preload finished, switching chapters **does not refetch and does not wait** (zero waiting).
- **FR-R4**: LRU image cache of **20 rendered images** (key = page index), evicts the oldest page; reset when entering a new chapter. Pre-renders at most 3 pages ahead (1 in webtoon mode) that are not yet cached.
- **FR-R5**: Download the current page with `ctrl+d` → `~/Downloads/Futon/`, filename `{Title}_{Chapter}_Pg{page}.{ext}` where `ext` matches the image data (jpg/png/webp/gif), sanitizes special characters, handles name collisions with `_1`...`_999` suffixes. The saved image is the source's original even when the reader shows a reduced one.
- **FR-R6**: Chapter image downloads: **max 4 concurrent**, prioritizing the current page → pages ahead → pages behind. Each image retries up to **3 attempts** on network errors, 5xx and 429; after a 429 it waits as long as the server asks, and a wait over 10s is an error at once. A download that brings no data for **15s** counts as a network error; a slow one that keeps moving has 2 minutes. A text response (e.g. an HTML bot check sent with status 200) is an error, not a page.
- **FR-R11**: A page that fails to download or decode does **not** end the chapter: that page shows "Lỗi trang N: … — [r] Thử lại", other pages and navigation keep working, and `r` downloads it again.
- **FR-R7**: `esc` = save history + flush + clear screen + return to chapter list (order guaranteed via `tea.Sequence`). From `esc` on, that reader paints nothing more: a page that finishes rendering meanwhile, or a later resize, must not draw over the next screen.
- **FR-R8**: Terminal resize → re-render the current page. The rendered cache is cleared, and renders started before a resize or a `w`/`ctrl+h` toggle are dropped, so no page is shown at an old size or in the other mode.
- **FR-R9**: `ctrl+h` toggles the reader footer/hint row. Hidden, the page is re-rendered to use the freed row; rendered cache is cleared so pages are not reused at the old size. The choice is kept across chapters and remembered in `userdata.json` (`reader_hide_footer`), like webtoon mode.

### 4.7 Image rendering

- **FR-G1**: Renderer choice. `FUTON_RENDERER` (`kitty`/`sixel`) wins. Otherwise the environment gives a first pick, so nothing waits: Sixel inside tmux or zellij (`TMUX` set with a `tmux*`/`screen*` `TERM`, or `ZELLIJ` set), else Kitty for `TERM=xterm-kitty`, `KITTY_WINDOW_ID`, Ghostty (`TERM=xterm-ghostty` or `TERM_PROGRAM=ghostty`), WezTerm, kwi and Warp (`TERM_PROGRAM`), else Sixel.
- **FR-G6**: At startup the terminal is **asked** what it draws, and the answer replaces the first pick; images already on screen are drawn again. A terminal picked as Kitty by name stays Kitty. Otherwise: Kitty when it is the only protocol the terminal reports or the terminal is kitty or Ghostty, else Sixel. When neither is reported, a notice says that images cannot be shown, on the search screen and in place of the page, instead of sending data the terminal cannot draw. zellij, and a terminal window that only inherited `TMUX`, keep the first pick.
- **FR-G7**: Inside tmux: Kitty graphics when the outer terminal is kitty or Ghostty and `allow-passthrough` is on, else Sixel when the outer terminal has it. With neither, the notice names the `allow-passthrough` setting if it is off. Kitty images are sent through passthrough and placed with Unicode placeholders, so tmux moves and hides them with the pane.
- **FR-G8**: The cell size in pixels comes from the operating system; where that gives none, from the terminal's answer, else 8x16.
- **FR-G2**: Images fit the terminal size, **leaving the last row** for the footer/flash, preserving aspect ratio (Catmull-Rom resize via `golang.org/x/image/draw`).
- **FR-G3**: Uses ANSI cursor positioning + screen clear (`\x1b[H\x1b[2J`); **no `\n` scrolling** in the reader.
- **FR-G5**: **No flicker between pages**: while a downloaded page renders (page change, scroll, preloaded chapter, `w`/`ctrl+h`), the previous frame stays on screen untouched; "Đang tải trang N..." appears only when the page is not downloaded yet. Each reader frame is one synchronized update (mode 2026), so terminals that support it never show the cleared screen before the image. For terminals without it (xterm, Konsole), a Sixel page that follows another is drawn over it without clearing the screen; only the cells where the old page shows outside the new one are erased, never a row of the new page. Konsole drops a whole image once one of its cells is erased, so there a page narrower or shorter than the one before still blinks once. A frame overtaken by a newer one before it was written is dropped.
- **FR-G4**: Kitty protocol: PNG (fastest compression level) → base64 → 2048-byte chunks. A page without color is sent as a grayscale PNG, about half the data and time.

### 4.8 Self-update

- **FR-U1**: On startup, checks GitHub `releases/latest` (5s timeout) in the background; `dev` version (built from source) **does not check**.
- **FR-U2**: If a new version exists → banner `"[!] Đã có bản cập nhật {version}. Thoát rồi chạy \`futon update\` để cài."`.
- **FR-U3**: Installing happens **only** from the CLI: `futon update` (also `futon --update`, `futon self-update`) runs outside the TUI, prints status and exits. It runs `install.sh` from the **release tag being installed** (`main` for dev builds), downloaded with `curl -f` to a `mktemp` file so an HTTP error aborts instead of running the error page. The binary is installed as `/usr/local/bin/futon`, owned by root with mode 755, so programs running as the user cannot replace it. The TUI never runs the installer: it may prompt for `sudo`, which does not belong inside a full-screen app.
- **FR-U4**: `/update` in search only checks: outdated → systemMsg "Có bản {version}. Thoát rồi chạy \`futon update\` để cài."; up-to-date → "Đã là bản mới nhất."; failure → the error; dev builds → a hint to run `futon update`.
- **FR-U5**: Version comparison is semver component-wise (strips the `v` prefix and the suffix of `git describe`: `1.4.1-3-gabc1234` counts as `1.4.1`).
- **FR-U6**: When the running binary (symlinks followed) belongs to a pacman, dpkg or rpm package, `futon update` never runs `install.sh`: it names the package manager's command (`pacman -Syu`, `apt upgrade`, `dnf upgrade`) and exits with status 1, for dev and versioned builds alike. The banner, the `/update` result and the dev hint then end with "Dùng trình quản lý gói: \`pacman -Syu\`." instead of `futon update`. The owner is looked up in the background, never while drawing.

### 4.9 Keybinding summary

The keybindings table in `README.md` is the user-facing source of truth; FR-R1/FR-R12/FR-H8 above are the normative requirements.
`tab` cycles search screens forward and `shift+tab` cycles them backward.

### 4.10 CBZ export

- **FR-E1**: `ctrl+e` in the chapter list or reader exports the focused/current chapter to `~/Downloads/Futon/{Title}_{Chapter}.cbz`; when a provider omits chapter numbers (HTML sources), the chapter title is used instead. `{Chapter}` is `Chap_{N}` for a bare chapter number and the chapter label as is otherwise ("Chương 12"), so names never repeat the word. When the chapter label starts with the manga title (some sources repeat it), that prefix is dropped. Names are kept under 200 bytes (file systems allow 255; Vietnamese letters take 2-3 bytes) by shortening the title; a chapter part over 100 bytes is cut and gets a checksum, so chapters cannot collide. Messages show paths with `~` for the home directory.
- **FR-E2**: Each CBZ contains `ComicInfo.xml` (original series/chapter titles, XML-escaped; only the file name is sanitized; `Number` is the number in the chapter label, omitted when there is none) and zero-padded page entries named `001.<ext>`, `002.<ext>`, ...
- **FR-E3**: A CBZ is only written when **every page** downloaded (pages download 4 at a time, with the FR-R6 retries); otherwise the export fails naming the page. The archive is written to a temp file and renamed, so a failed export leaves no partial `.cbz`.
- **FR-E4**: `ctrl+a` in the chapter list exports every chapter into `~/Downloads/Futon/{Title}/`, one CBZ per chapter, showing `{done}/{total}` progress as each chapter finishes; `esc` cancels it (after the chapter in progress). Chapters that would share a file name (e.g. MangaDex oneshots with neither number nor title) get `_2`, `_3`... so none overwrites another. When the source limits requests (HTTP 429), the export waits as long as the server asks and tries the chapter again, up to 3 times and at most 2 minutes each. Meanwhile the progress line counts down ("MangaDex giới hạn tốc độ, thử lại sau 45 giây (12/80)..."); `esc` cancels the wait at once. Chapters that fail are skipped and named in the final flash with `{success}/{total}` (the first 5, then `+N`). Progress keeps updating while a chapter is being read. A chapter whose `.cbz` is already in that folder is skipped, so a cancelled export continues where it stopped; the final flash says how many were skipped, and deleting a file exports it again. Chapters that share a file name with another are always exported again, since their `_2`, `_3` may belong to a different chapter by now.
- **FR-E5**: The result of an export (`ctrl+e` or `ctrl+a`) is shown on the screen that is open when it finishes, and no export message stays behind on the chapter list.

## 5. Non-Functional Requirements

- **NFR-1**: The terminal must support Kitty Graphics Protocol or Sixel (see the terminal compatibility table in `README.md`).
- **NFR-2**: The UI must not block — all network and disk I/O lives in `tea.Cmd` / goroutines, never blocking `Update`.
- **NFR-3**: Key input must respond instantly; network search must not freeze the interface.
- **NFR-4**: Local data safety — write files with 0644, do not overwrite unnecessarily.
- **NFR-5**: Cross-compilation without CGO (`CGO_ENABLED=0`).
- **NFR-6**: Text from sources (titles, authors, genres, chapter names) has control characters removed before use, and the reader strips them again before writing raw to the terminal, so a crafted title cannot send terminal escape sequences (clipboard writes, screen changes). Images from sources are capped at 32 MB downloaded and 50 megapixels decoded, so a crafted page (a decompression bomb) fails like a broken page instead of exhausting memory. HTML pages and API replies are capped at 16 MB, unpacked, for the same reason.

## 6. Data & Storage

| What | Path | Format |
|---|---|---|
| Favorites + source toggles + chapter language | `~/.config/futon/userdata.json` | JSON: `sources[]`, `favorites[]`, `chapter_lang` |
| Reading history | `~/.config/futon/history.json` | JSON array of records, newest first (`provider` + `manga_id` key in memory); `read_chapters` and `read_before` are optional |
| Downloaded images | `~/Downloads/Futon/` | Original format (JPG/PNG/WebP/GIF) |

- **Migration**: on first run after upgrade, if `userdata.json` does not exist, old `favorites.json` + `sources.json` are auto-merged into `userdata.json` and the 2 old files are deleted (one-time).
- Source toggles are stored by **provider name**; all enabled by default.
- **Locations**: the config folder is `$XDG_CONFIG_HOME/futon` when that variable is set, unless `~/.config/futon` already exists (existing data is never orphaned). Downloads go to `{Downloads}/Futon`, where `{Downloads}` is `XDG_DOWNLOAD_DIR` (environment or `user-dirs.dirs`, e.g. `~/Tải xuống` on a Vietnamese desktop), else `~/Downloads`.

## 7. Platform

- **Language**: Go ≥ 1.26 (minimum in `go.mod`; releases are built with the latest stable Go); build/test commands live in `AGENTS.md`. `go install github.com/KabosuNeko/Futon/cmd/futon@latest` builds a `dev` version named `futon`.
- **Release**: GoReleaser — Linux + macOS × amd64 + arm64; `v*` tags; version injected into the binary (`main.Version`).
- **Supported terminals**: Kitty, WezTerm, Ghostty, kwi, Warp (Kitty graphics); foot, iTerm2, Konsole, Windows Terminal, VS Code (with images enabled), Rio, Contour, mintty, mlterm, XTerm (Sixel); tmux on top of kitty or Ghostty (with `allow-passthrough on`), or built with Sixel on top of a Sixel terminal; zellij on top of a Sixel terminal. No images: Alacritty, GNOME Terminal and other VTE terminals, plain st.

## 8. Architecture Constraints

- Manga ID is an **opaque string** — UUID (MangaDex), URL path (HTML providers) — its format must not be assumed.
- Code structure, provider interface, and conventions live in `AGENTS.md`.

## 9. Definition of Done (for every change)

1. Clean build: `go build ./...`.
2. Tests pass: `go test ./...` and `go test -race ./...`. CI (`.github/workflows/ci.yml`) runs gofmt, `go vet`, `staticcheck`, `go test -race` and Linux/macOS builds on every push and PR; the release workflow runs vet + tests before GoReleaser, so a failing tag publishes nothing.
3. Regression test for any changed TUI/storage behavior.
4. `SPEC.md` / `README.md` updated if user-facing behavior changes.
5. No type-error suppression; no removed tests.
