# Greedster

Family income and expense tracker: a Fyne app with SQLite on each device, synced peer-to-peer over the home LAN, no server. Lost data or devices that stop syncing are the worst bugs this project can ship; weigh every change against them.

## Commands

- Commands live in `Taskfile.yml` ([go-task](https://taskfile.dev)). Add new ones there; do not create a Makefile.
- `task check` runs `lint` (golangci-lint, `.golangci.yml`, whether the Android patches still fit `go.mod`'s Fyne, and whether `internal/ui/licenses.txt` is up to date), `arch` (go-arch-lint, `.go-arch-lint.yml`: the layers below) and `test` over `internal/`. In WSL it also runs `task package:windows:test`: the `internal/ledger` tests built in Docker and run on Windows itself, without those that listen on the network. A change is done when it passes. CI (`.github/workflows/check.yml`) runs `task ci` on every push to `main` and pull request: the same without Windows, and with `-race` on everything outside `internal/ui` and on its end-to-end tests with work off the UI goroutine. `UI_RACE` in `Taskfile.yml` finds those by a word in their names, so give a new one such a name. Tools run pinned via `go run`; bump versions in `Taskfile.yml` vars.
- `internal/ui/e2e_test.go` is the regression suite: whole devices driven through their forms, synced over loopback, offline. A user-visible feature is done when a scenario there covers it.
- `task e2e-lan` (Docker) runs `internal/ledger/lan_test.go` as one device per container on a private network (`test/lan/`): real discovery, port 47231, a Windows-style firewall and another family. Run it after touching `sync.go`.
- `cmd/greedster` needs CGO plus OpenGL/GLFW headers, so `task build` may fail on a headless machine. That is the environment, not a bug to fix.
- `task package` (or `task package:windows` / `task package:linux`) builds the Windows installer and the Linux bundle into `dist/`. fyne-cross builds the binaries in Docker, then the tasks in `packaging/Taskfile.yml` package them. `fyne-cross/` is fyne-cross's work folder, removed after each build. Releases build with go.mod's `toolchain` (the images' own Go is older), so bump it on each Go security release; `task vuln` must stay clean.
- `task licenses` rewrites `internal/ui/licenses.txt`, the licenses the app shows and so carries in every copy. Run it after a module is added or updated; `task lint` fails until then. A font, icon, jar, library or network of others comes with its license: beside it, or in `packaging/licenses/` if only the build has it, and with a line in `packaging/licenses.sh` when it is not in that folder.
- After a UI change, run `GREEDSTER_SHOTS=<dir> go test ./internal/ui/ -run TestScreens` and look at the PNGs: every screen at desktop and phone width.
- `task package:windows` makes the MSI from `packaging/windows/greedster.wxs` with wixl. Its `UpgradeCode` is frozen. A new one installs a second Greedster beside the old. After touching `packaging/windows/`, install, upgrade and uninstall it on a real Windows machine; no test here runs it. Windows Installer cannot open a package on `\\wsl.localhost`, so copy it to a Windows drive first.
- `task package:android` builds the APK and signs it with the family's key, asking for its password. The key lives outside the repository, and only a person makes it (`task package:android:key`) or types its password; never ask for either. `packaging/android/key.sha256` pins its fingerprint and is as frozen as the MSI's `UpgradeCode`: another key cuts every phone off from updates. So is the package name, `ANDROID_ID` in `packaging/Taskfile.yml` and the same in the manifest: it is registered with Google together with that key, and it is not the `ID` of `FyneApp.toml`, which names the folder with the entries on Windows and Linux. To try a build, use a throwaway key in a folder outside the repository: both tasks take `OWN=<folder>` and read the password from a terminal or stdin (`android:key` reads it twice). After touching `packaging/android/`, install the APK and update it over the previous one on a real phone, and try a finger on it: right after a start tap the amount and type (no digit lost, no Paste menu), tap Save right after the last digit while drifting a little, hold an entry (it asks to delete), read a family's QR code, and in a new entry a receipt by its QR code and another by its print; with a screen lock on the phone and "Unlock with fingerprint or PIN" turned on, start the app, close the question, open it by its button, come back after a minute with a form half filled, look at the list of recent apps, and show the family code. Turn it off, share the family code and, with the sheet open, look at that list again: the code must not be in it. After touching `Owner.java` or sharing, do the same on Android 10, also without a fingerprint sensor; no test here runs it. Open the app over itself too (`adb shell am start -f 0x10008000 -n io.github.romanovna.greedster/org.golang.app.GoNativeActivity`): it must still redraw and take touches. Opened without `-f` and then by its icon, it must be one window: one Back leaves it. After touching `fyne.patch`, or for a new Fyne, run `task package:android:test` too: Fyne's own touch tests on the patched copy.
- `task live` (Docker) starts the real app on a virtual screen, cut off from the family's devices. `task live:samples` starts it with the samples in its file picker, and `NET=bridge` gives it internet for rates. `task live:do -- <xdotool args>` acts on it and screenshots it to `test/live/out/last.png`. It is for a look at the real window when the user asks for one; regression stays in `internal/ui/e2e_test.go`.
- `task e2e-live` (Docker) runs the built app in three containers (`test/live/compose.yaml`, `internal/ledger/live_test.go`): two of one family must get each other's entries, a neighbour none, with no Fyne thread errors in `test/live/out/e2e/*.log`, and the neighbour's list must scroll after its app stood still for 75 s. Run it after touching `sync.go`, how sync reaches widgets or how the app quits, and after a Fyne upgrade: quitting on a signal relies on when Fyne sets its own handler.

## Layout

- `internal/ledger/`: storage, sync, amounts, exchange rates. Pure Go plus SQLite, no Fyne.
- `internal/importer/`: bank statements in PDF, CSV parsing, family accounts and transfers within the family. Pure Go, no Fyne.
- `internal/receipt/`: what a receipt says, by its QR code or its printed text. Pure Go: the networks come to it as functions.
- `internal/ui/`: window and forms. It stays free of `fyne.io/fyne/v2/app`, so it renders headless under Fyne's test driver.
- `cmd/greedster/`: wiring only, with what a platform answers only through C (`zone_android.go`) or the linker (`pagesize_android.go`), and the networks that read receipts (`reader_android.go`). Git does not have those: `packaging/android/Dockerfile` downloads them, and `build.sh` puts them into the APK as its assets.
- `packaging/<platform>/`: what turns a binary into that platform's installer; `packaging/Taskfile.yml` holds the `package:` tasks. A new platform gets its folder there and its output in `dist/`. The manifest and `back.patch` in `packaging/android/` make Back and the keyboard work. No test here runs them: after touching them or bumping Fyne, press Back in a calendar, a form and an open keyboard, and type two amounts in a row, on Android 16 and on an older one.
- `internal/samples/`: made-up statements in each bank's layout and CSV files. The PDF import tests build their fixtures from it and `task samples` writes them out, so a new bank or import format gets its builder there. Never copy a value from a real statement.
- `test/`: the Docker stands of `task e2e-lan` (`test/lan/`), `task e2e-live` and `task live` (`test/live/`). The tests they run stay in `internal/ledger/`.
- `dist/`: what the tasks make, installers and `task samples`. Git ignores it.
- `task arch` enforces this. A new Fyne package in `internal/ui/` goes into the `fyne` vendor list of `.go-arch-lint.yml`.
- `FyneApp.toml` stays at the root, where fyne-cross reads it. Before a release bump by hand `Build` by one and `Version`: 0.3.0 for new features, 0.2.1 for fixes alone. Installed apps find a release by the repository's address and its tag `v<Version>`, and its files by the names in `dist/` (`internal/ledger/release.go`): change none of them, and publish a release only with all three files in it. The icon is `packaging/Icon.png`, drawn in `Icon.svg` beside it, and Android's layers of it are in `packaging/android/`; redraw all of them when `Icon.svg` changes.

## Stored data is a protocol

Family devices run different app versions and merge each other's data, so the storage format is a wire format.

- All synced data is cells `(entity, field, value, ts, device)`; the newest `(ts, device)` wins per cell. Write through `Store.write` / `upsertSQL` so timestamps stay monotonic (`nextTS`). Imported and monthly entries carry `generatedTS` instead, `RenameCategory`, with the icon it takes along, and a match with a statement go one above the cells they replace, and `Revive` keeps the timestamps of the backup, so a person's edit beats them.
- Extend by adding new fields or new entity prefixes. Existing field names, meanings and value encodings are frozen: old versions keep and forward cells they don't know.
- Deleting is a permanent tombstone cell `deleted=1` that wins over concurrent edits. Rows in `cells` are only ever upserted.
- Money is `int64` minor units. `float64` appears only in converted report totals (`Money`).
- Dates are `"2006-01-02"` strings without a time zone, so every device files an entry under the same month.
- `meta` holds device-local settings that never sync. Anything that must sync is a cell.
- `internal/ledger/protocol_test.go` pins this format, with real sync bodies in `internal/ledger/testdata/` (v0.1.0 for the cells, greedster/3 for the sealed box, greedster/4 for the sync step and its tree prints) and a real family file. If it fails, the change needs the Ask-first talk; never edit the test to pass.
- A family shares one random 256-bit code, never a human password: synced data may end up somewhere public, where only such a secret holds. `internal/ledger/crypto.go` derives every key from it by HKDF (one label per use) and seals every payload in its box.

## Concurrency

- Sync and rate fetching run on background goroutines; they reach widgets only through `fyne.Do`, and start only once the event loop runs (`ui.Show`): before that `fyne.Do` on Android calls its function at once, on the goroutine that asked. The callback of a file picker needs `fyne.Do` too: Android calls it on a thread of its own, and no test here shows it.
- `Store` keeps exactly one SQLite connection (`SetMaxOpenConns(1)`) so UI and sync never hit "database is locked".

## Conventions

- UI strings are written in Russian and wrapped in `tr("…")`, with an English entry in `internal/ui/i18n.go`; `TestTranslations` fails on a missing one. Importer errors are Russian `fail("…")` texts, translated by ui through `importError` and checked by the same test. Amounts go through `num()` (`ledger.RU` / `ledger.EN`). Identifiers and comments in English.
- Preset category names are stored in Russian on every device and only displayed translated (`categoryKey` maps back), so totals never split by language.
- Comments give the why in one line. A known limit gets `// shortcut: <limit>, <when to upgrade>`.
- A fix extends the test that already covers its rule, often by a row in a table; a new test is for a rule none covers.
- Tests use a temp DB (`t.TempDir()`) and `httptest`; point `ratesURL` and `releasesURL` at a test server instead of the network.
- `README.md` (English) and `README.ru.md` (Russian) are for a first look: what the app can do and how to start. `docs/guide.md` and `docs/guide.ru.md` are for a family that uses it: install, sync, how not to lose entries, import. None of them says how each screen works. The two languages say the same thing: a change to one goes into the other in the same change. How to build goes into `docs/CONTRIBUTING.md` (English). Update them when a user-visible feature, a currency or a bank in `banks` (`internal/importer/pdf.go`) is added or removed; menu and field names match `internal/ui/i18n.go`.
- `GLOSSARY.md` (English) names the domain. Use its words in code, comments and docs, not the ones under `_Avoid_`; a new or changed term goes there in the same change.
- `docs/architecture.md` (English) is the high-level design. Update it in the same change when a component, entity prefix, sync, crypto or backup step, a limit in its tables or a `shortcut:` is added, removed or changes meaning. It holds decisions and what breaks without them. What a screen shows, how a function works or what a patch mends stays in code comments, not there.

## Ask first

- Any change to `magic`, `syncPath`, `Port`, `fileHead`, the family code format, the HKDF labels or box layout in `internal/ledger/crypto.go`, the `Cell` JSON tags or the cell schema: it splits the family into devices that cannot sync.
- Adding a dependency. Fyne, go-sqlite3 and gopdf (bank statements in PDF) are the whole budget, and in the Android APK alone ZXing (reads QR codes) and ONNX Runtime with networks of PaddleOCR (read the print of receipts).
- Removing a user-visible feature.
