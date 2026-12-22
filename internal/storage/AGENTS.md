# internal/storage

## Runtime State

- Favorites + source toggles + `/lang`: `~/.config/futon/userdata.json` (read-modify-write guarded by a mutex)
- Reading history (last chapter + page and the chapters read to the end per manga, keyed by provider + manga ID): `~/.config/futon/history.json`
- Downloaded images and CBZ: `{Downloads}/Futon/` (`XDG_DOWNLOAD_DIR` or `user-dirs.dirs`, else `~/Downloads`); the config folder honours `XDG_CONFIG_HOME` unless `~/.config/futon` already exists. Tests isolate both through `HOME` and unset the XDG variables in `TestMain`.
- History flushes are serialized and merge entries written by other Futon windows; `cmd/futon/main.go` flushes after the program exits (also on `SIGTERM`/`SIGHUP`).
- File names come from `export.FileStem` (title prefix dropped from chapter labels, kept under 200 bytes).
- Old `favorites.json` and `sources.json` are auto-migrated to `userdata.json` on first launch.
