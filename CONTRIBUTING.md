# Contributing

Rules for people and coding assistants changing this code. They exist because this program deletes and overwrites files. If you use an assistant, point it here first.

## Setup

- Use the Go version in `go.mod` (`export GOTOOLCHAIN=go1.27.5`; a newer Go breaks the Wails command) and the Node and npm versions in `frontend/package.json`. Run `scripts/verify-quick.sh` and all `npm` commands inside the pinned `npm exec` shell from the [README](README.md#development) (`devEngines` rejects other Node/npm versions). Install with `npm ci` and keep the lockfile.
- `scripts/install-local-mac.command` builds the pinned Wails command into `.bin/wails` and the app into `build/bin`.
- zstd support wraps the C library through cgo, so builds need a working C compiler (Xcode Command Line Tools on macOS).
- Regenerate `frontend/wailsjs` only when a bound Go method or type changes: `.bin/wails generate module`, then `npm run wailsjs:normalize` in `frontend`.
- macOS is the only supported platform. Keep platform code in files with a GOOS suffix or build tag.

## Never break these

- Every read, open and change of a file goes through the filesystem policy checks in `internal/fsbrowser`. The frontend never decides filesystem policy.
- Write to a temporary sibling, then commit with an atomic rename. Never delete a target before its replacement is ready. If there is no safe way to commit, fail. The one opt-in exception is the backup swap for SFTP servers without `posix-rename`, which keeps the old content until the new file is in place.
- Never follow symlinks, including one swapped in while an operation runs.
- Remove a source only if it is still the object that was transferred.
- Delete exactly the planned entries. Never use `RemoveAll` on user files. Cleanup removes only temporary files the operation created itself.
- A Trash failure never falls back to a permanent delete.
- A problem with one entry affects that entry and what depends on it; the rest continues and the problem is reported.
- One conflict decision per operation, no prompts per file.
- Nothing is extracted outside the chosen folder, and no extracted symlink points outside it.
- Passwords and passphrases never go into the preferences file, errors or logs. Errors do not reveal private SFTP details either.

## Structure

- There is one file-operation core: sessions, queues, pause gate, workers, speed limiter, audit. Extend it, do not add a second one.
- One operation has one speed limit shared by all its workers. Progress counts bytes only after they are written.
- Long-running work can be canceled, and whoever starts workers waits for them. `Browser.Close` waits for everything.
- `App.svelte` is wiring. Logic belongs in the controllers and helpers under `frontend/src/lib`.
- New Svelte code uses runes, snippets and callback props.
- Network rows, Search and Flat view results are never operation targets. Archives are read-only.
- Every option and control has a tooltip that explains it.
- Colors and fonts come from named tokens, see the [styling guide](frontend/src/styles/README.md).
- [adaptive_result_lock_order.md](internal/fsbrowser/adaptive_result_lock_order.md) documents the lock order for large result lists.

## Checks

| Command                                            | When                                                                                                                                               |
| -------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| `scripts/verify-quick.sh`                          | Always (run inside the pinned `npm exec` shell from [README.md](README.md#development))                                                               |
| `go test -race ./...`                              | Changes to sessions, workers, the limiter or SFTP                                                                                                     |
| `npm run test:e2e` in `frontend`                   | Changes to the UI (requires `.bin/wails`, `npm run playwright:install`, and `wails dev` stopped first)                                                |
| `npm run test:coverage` in `frontend`              | Changes to operation or window controllers                                                                                                         |
| `npm run test:image-viewer-coverage` in `frontend` | Changes to the image viewer                                                                                                                        |
| `scripts/verify-image-viewer-native.sh`            | Changes to image decoding. Needs `vips`; downloads a CC0 sample photo from raw.pixls.us unless `RIZEK_IMAGE_ARW_FIXTURE` points to a Sony ARW file |

`RIZEK_VERIFY_DEVICE_TEST=1 go test ./internal/fsbrowser` additionally tests verify-after-write and Delete on temporary disk images.

Run E2E tests only through the repository scripts; they set up the sandbox. Do not hide a flaky test behind retries or sleeps.

## Version pins

Do not bump these without checking the reason:

| Pin                             | Reason                                                                                                                                                  |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Wails 2.12.0                    | The development overlay in 2.13–2.17 crashes during startup. The price: `wails dev` lacks the cross-origin and DNS-rebinding protection added in 2.17.0 |
| `clir` 1.3.0 (in `tools/wails`) | 1.7.0 drops the default flag values of the Wails command                                                                                                |
| TypeScript 6.0.3                | Supported range of `svelte-check` and `typescript-eslint`                                                                                               |
| Svelte 5.61.1                   | 5.62 deprecates syntax that many components still use                                                                                                   |
| `prettier-plugin-svelte` 4.1.1  | 4.2.0 reformats many files                                                                                                                              |
| `htmlparser2` 12.0.0 override   | The version `postcss-html` asks for pulls in a vulnerable `domutils`                                                                                    |

`tools/wails` is a separate Go module so that the Wails command's dependencies stay out of the app.
