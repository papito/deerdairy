# What to take from PocketBase: migrations, routes, embedded UI

Research for issue #2. It feeds #14 (storage and encryption) and #21 (frontend stack and editor).

Source: PocketBase at commit [`7f2773e`][commit] (v0.40.6 plus a readme note), read but not built or run. Checked 2026-12-24.

> **PocketBase has moved.** The GitHub repository was archived on 2026-10-26, and development continues at [ganigeorgiev.com][readme-moved]. The links below point to the last GitHub commit. I compared the main files cited here with the current release, v0.43.3: the patterns are the same, and the differences that matter are listed [at the end](#changes-since-the-pinned-commit).

## Short answer

Three patterns suit Deer Dairy with small changes:

- **Migrations are ordered Go functions compiled into the program**, applied in one transaction, with a record of what has run.
- **Routes use Go's standard `http.ServeMux`**, with one registration function per feature and handlers that return an error.
- **The built UI is embedded with `go:embed`**, so the release is one file and building it needs only Go.

Most of the rest exists because PocketBase is a general-purpose backend that other people extend: about 80 hooks, middleware priorities and removal, two migration lists, automatic and JavaScript migrations, swappable SQLite drivers, a second database for logs, S3, automatic TLS and open CORS. Skip it.

PocketBase offers no model for three things Deer Dairy needs:

- **Encryption.** Only its settings can be encrypted, and a comment in the code says this "doesn't really accomplish much" ([source][settings-note]).
- **Migrating a locked Journal.** PocketBase migrates before it starts serving. Deer Dairy cannot: it needs the Passphrase first, and the UI that asks for it is served by the program.
- **Protecting a local server from other sites.** PocketBase allows every origin and relies on tokens (see [Routes](#routes-middleware-and-hooks)).

Treat PocketBase as a source of ideas, not a dependency. It is [not yet at 1.0][readme-warning], its import path has just changed, and it would bring in far more than the app uses. It is [MIT-licensed][license], so any copied code must keep its notice.

## Recommendations

### For #14: storage and encryption

1. **Migrate after unlock.** Start the server with only the UI, status and unlock routes. Once the Passphrase opens the Journal, check its version, migrate, and only then enable the Journal routes.
2. **Keep two version numbers.** The encryption format version must be readable before unlock. The schema version can live inside the encrypted data.
3. **Refuse a Journal that is newer than the program.** PocketBase does not check this; an older program opens a newer database without a warning.
4. **Copy the encrypted Journal before migrating it, and use that copy as the way back.** Skip "down" migrations, the functions that undo a migration.
5. **Apply all pending migrations in one transaction**, and never touch other files from inside a migration.
6. **Write migrations as Go functions, not only SQL files.** If records are encrypted one by one, a migration that changes their content must decrypt and re-encrypt them in Go. If the whole file is encrypted, plain SQL is usually enough.
7. **Decide on attachments with crash safety in mind.** Inside the database, an entry and its files commit together. Beside it, they cannot, and PocketBase shows the resulting gaps (see [Data directory](#data-directory)).
8. **If SQLite is chosen, use `synchronous=FULL`.** PocketBase uses `NORMAL`, which can lose the latest commits in a power cut.

I found no database encryption in PocketBase's default driver. Whole-file encryption would therefore probably need another driver (#5). Encrypting records one by one works with this one.

### For #21: frontend stack and editor

1. **Make "`go build` works without Node" a requirement**, whichever stack is chosen. PocketBase meets it by committing the built UI.
2. **Consider a UI with no build step first**: plain JavaScript modules, with libraries stored in the repository, all embedded as they are. PocketBase loads its editor (TinyMCE) this way. It works only if the editor from #7 does not need a bundler.
3. **If a bundler is needed, commit its output and have CI rebuild it and fail on any difference.** Strangers can then check that the shipped UI matches the source.
4. **Use one origin in development.** Let the Vite dev server [proxy][vite-proxy] API calls to the Go program. PocketBase calls it across origins, which works only because its CORS is open.

## Borrow, adapt or skip

| Pattern | Verdict | Why |
|---|---|---|
| Migrations as Go functions in the program | Borrow | Nothing to ship separately; can transform encrypted data |
| All pending migrations in one transaction | Borrow | A failure leaves the database as it was |
| Registering through `init()` and file names | Adapt | One explicit, numbered list is easier to read, and no migration goes missing because of a forgotten import |
| Table of applied file names | Adapt | One author and one ordered list need only a number, such as SQLite's [`user_version`][sqlite-user-version] |
| Migrating at startup | Adapt | Must wait for the Passphrase |
| Printing an error and exiting on failure | Adapt | Nobody sees a terminal after a double-click; show it in the UI |
| Down migrations, `history-sync`, reapply conditions | Skip | A copy made before migrating is simpler and safer |
| Automatic and JavaScript migrations, two lists | Skip | They serve people who build their own schema on PocketBase |
| Standard `ServeMux`, one `bind…` function per feature | Borrow | Little code, no dependency |
| Handlers that return errors, handled in one place | Borrow | Consistent responses; one place to keep Journal content out of errors |
| Router groups with middleware | Adapt | Keep the grouping; use a fixed order in code |
| Middleware ids, priorities, removal; event hooks | Skip | They let outside code change the app |
| Request log with full URLs | Skip | Would write search text to disk unencrypted |
| `go:embed` in a small `ui` package | Borrow | One-file release |
| 14-day caching of all UI files | Adapt | Cache only files with a hash in their name; send Journal data with `no-store` |
| Security headers and content policy | Adapt | Good base; remove the exceptions for map services and `127.0.0.1:*` |
| One data directory with a `--dir` flag | Adapt | Use the user's own app folder, not the program's, and restrict access to it |
| Temporary files inside the data directory, cleared at startup | Borrow | Renames stay on one disk; leftovers from a crash are removed. Anything put there must be encrypted |
| Pure Go SQLite driver | Borrow, unless #14 needs whole-file encryption | One machine can build for every platform |
| One function that opens the database | Borrow | Keeps the driver easy to change; no public setting needed |
| Separate read and write connection pools, second database | Skip | They serve many simultaneous users and heavy logging |
| Cobra commands, with `serve` required | Skip | Opening the app with no arguments should start it |
| Opening the browser once the server is listening | Borrow | Exactly what a double-click needs |

## Evidence

### Migrations

**Registration.** A migration has an `Up` function, a `Down` function, a file name and an optional reapply condition ([source][mig-struct]). Each file registers itself from `init()`, and its name is read from the source file at run time ([source][mig-register]). The program must import the package for its side effects ([source][pb-import]); without that import, the migrations do not exist.

There are two lists: PocketBase's own and the user's ([source][mig-lists]). Files are named `<unix time>_<description>` ([source][mig-filename]).

**Order.** Each list is sorted by file name ([source][mig-sort]). A migration runs if its name has not been recorded, not if it is newer than the last one ([source][mig-check]). One added later with an older timestamp therefore still runs. That helps teams that merge branches; Deer Dairy does not need it.

**Applying.** All pending migrations run inside one transaction, so either all are applied or none ([source][mig-up]). Two limits matter:

- *There are two databases, and they do not commit together.* The transaction on `data.db` is nested in one on `auxiliary.db` ([source][mig-nested]). SQLite does not make a commit across WAL files [atomic][sqlite-attach], and here they are separate connections as well. Keep Deer Dairy's state in one database.
- *Only database changes are undone.* One migration deletes the old `logs.db` file before the commit ([source][mig-side-effect]); a later failure would not bring it back.

SQLite also ignores `PRAGMA foreign_keys` [inside a transaction][sqlite-fk], so a migration that rebuilds a table cannot switch those checks off midway.

**Tracking.** The `_migrations` table stores the file name and the time applied ([source][mig-table]). It has no checksum, so an edited migration is not noticed. Names in the table that the program does not know are ignored, which is why an older program accepts a newer database.

**Reverting.** `migrate down [n]` asks for confirmation, then reverts the last *n* ([source][mig-down-cmd]). `Down` is optional: if it is missing, the record is removed and the schema stays changed ([source][mig-down]). Five of PocketBase's eight own migrations have no `Down` ([example][mig-nil-down]).

**Old migrations depend on current code.** Several load and save collections through the live application code ([example][mig-live-code]), so a later code change can alter what an old migration does. The v0.23 set is marked for [deletion in a future version][mig-delete-note]. Someone may open a Journal after skipping years of releases, so Deer Dairy's migrations should use SQL and helpers that never change, and should never be deleted.

**Tests.** The test app copies a data directory, opens it and applies any missing migrations ([source][tests-app]). Borrow this: keep a sample Journal from each release and migrate every one in tests.

### Startup and failure

1. `Bootstrap` creates the data directory, opens both databases, runs PocketBase's own migrations, then loads settings ([source][bootstrap]). This happens before almost any command, not just `serve` ([source][execute]).
2. `serve` runs all remaining migrations before it builds the router or opens a port ([source][serve-migrate]).
3. If a migration fails, the transaction is rolled back and the error names the file ([source][mig-error]). The error travels up to `main`, which logs it and exits ([source][main-fatal]).

There is no automatic copy before migrating. Only the `update` command makes one: by default, it backs up the data after replacing the program and before the new version first runs ([source][update-backup]).

### Routes, middleware and hooks

**Routes.** The router is a thin layer over `http.ServeMux` ([source][router-doc]); it replaced the Echo framework in v0.23 ([changelog][changelog-023]). `NewRouter` binds the default middleware, creates the `/api` group, and calls one `bind…Api` function per feature ([source][new-router]). Each function adds its routes to a subgroup ([example][bind-example]).

**Errors.** Handlers return an error, and one function turns it into a JSON response ([source][error-handler]).

**Middleware and hooks share one mechanism.** A handler has an id, a priority and a function, and must call `e.Next()` to continue ([source][hook-handler]). Handlers are sorted by priority, and one with the same id replaces the earlier one ([source][hook-bind]). A route can also remove a parent's middleware by id ([source][route-unbind]). This lets outside code rearrange the app. It also means the order in the code may not be the order that runs, which is a poor trade for security checks in a small app.

The central `App` interface has 193 methods, 83 of them hooks ([source][app-interface]).

**What not to copy for the local server (#6, #22):**

- CORS allows every origin by default ([source][cors-default]), and the UI keeps its token in browser storage ([source][ui-auth-store]).
- I found no check that the request's `Host` header is expected. That check is the usual defense against DNS rebinding, where another site's domain is pointed at the local server.
- The request log keeps up to 3,000 characters of each URL, including the query ([source][log-url]), for five days by default ([source][log-days]). Deer Dairy can log the matched route instead; Go provides it as [`Request.Pattern`][go-request-pattern].

**Worth copying:** the standard security headers ([source][sec-headers]), and opening the browser with a short-lived token in the URL fragment ([source][installer]) once the port is open ([source][serve-listen]). Browsers do not send the fragment to the server, so the token stays out of request logs.

### UI: build, embedding, development and release

**Stack.** The dashboard is a single-page app that talks to the JSON API. It is built with Shablon, a 7 KB UI library, and Vite ([source][ui-readme]). The UI was rewritten from scratch in v0.37 ([changelog][changelog-037]); [`CONTRIBUTING.md`][contributing-svelte] still says Svelte at this commit, which is out of date.

Shablon, TinyMCE 6.8.6 (MIT) and two other libraries are not bundled. They are stored in the repository and loaded as separate script files ([page][ui-index], [TinyMCE][tinymce]).

**Embedding.** A 15-line package embeds `ui/dist` and exposes it as a file system ([source][embed]). A `no_ui` build tag leaves it out ([source][embed-no-ui]). The built files, about 3 MB, are committed. This matters because a `go:embed` pattern that matches nothing [fails the build][go-embed], and because PocketBase is imported as a Go library, where nobody would run npm.

| | Development | Release |
|---|---|---|
| UI served by | Vite on port 5173, with hot reload ([source][ui-readme]) | The Go program, at `/_/` ([source][serve-ui]) |
| API address | `http://127.0.0.1:8090`, another origin ([source][env-dev]) | Relative, same origin ([source][env-prod]) |
| Caching by the Go program | Off in dev mode | 14 days for everything except the start page |
| Node needed | Yes | Only to rebuild the UI; CI does so for each release ([source][ci-ui]) |

**Caching gap.** The 14-day rule also covers files without a hash in their name, such as those in `libs/`. After an update, a browser could keep using the old ones. In the server code, I found `no-store` only on the realtime stream ([source][no-store]). Deer Dairy should send it with all Journal data, or the browser may keep decrypted text in its disk cache.

**Content policy.** Scripts may come only from the program itself and `http://127.0.0.1:*`; inline styles are allowed ([source][csp]). Deer Dairy should remove the second source, because it trusts any program listening on the computer.

### Data directory

By default it is `pb_data`, next to the program ([source][data-dir-default]):

| Path | Content |
|---|---|
| `data.db` | Main database, including `_migrations` |
| `auxiliary.db` | Logs |
| `storage/<collection>/<record>/<file>` | Uploaded files |
| `backups/` | Backup zip files |
| `.pb_temp_to_delete/` | Temporary files, removed at startup |
| `.notify/`, `.autocert_cache/` | Sync between processes; TLS certificates |

Sources: [names][dir-consts], [record path][record-path], [collection path][collection-path].

**Location.** A folder next to the program suits a server. An installed desktop app may not be able to write there. Go's [`os.UserConfigDir`][go-userconfigdir] gives a suitable parent on macOS and Windows; on Linux it returns the settings folder, so #26 should decide whether to use the data folder instead.

**Permissions.** The directory is created with mode `0777`, reduced only by the system's default mask ([source][bootstrap-mkdir]). Use `0700`.

**Uploaded files.** These steps are the useful part for #14 and #17:

1. New files are saved before the database row is written ([source][file-upload]). Locally, that means a temporary file, then a rename ([source][file-rename]).
2. If the row fails, the new files are deleted. If that fails too, a warning is logged ([source][file-fail]).
3. Replaced files are deleted only after the row is saved ([source][file-after]).

The order is right: a row should not point to a missing file. Three gaps remain:

- A crash between steps leaves files that no row refers to. I found no startup check for them.
- I found no flush to disk before the rename, so a power cut could leave an empty or partial file.
- Stored names include the original file name ([source][file-name]), which would reveal content even if the file itself were encrypted.

If attachments stay beside the database, Deer Dairy should use random names, flush before renaming, commit the row, and then remove unreferenced files during an integrity check.

**Backups.** PocketBase copies each database with `VACUUM INTO` and then zips the directory ([source][backup]). Copying only the live file would be unsafe, because in WAL mode [recent commits may be only in the separate `-wal` file][sqlite-wal]. The zip is not encrypted.

### SQLite driver

**Which.** [`modernc.org/sqlite`][go-mod] v1.60.1, a translation of SQLite into Go that needs no C compiler.

**Why.** The docs say PocketBase "doesn't require CGO because it uses the pure Go SQLite port" ([docs][docs-driver]). In practice, one Linux job builds for Linux, Windows and macOS with `CGO_ENABLED=0` ([source][goreleaser]). I found no longer explanation from the author.

**Changing it.** The app accepts a function that opens a database ([source][dbconnect]), and a build tag removes the default driver ([source][no-default-driver]). The changelog names SQLCipher as one use ([changelog][changelog-023-driver]).

**Settings.** WAL, `synchronous=NORMAL`, foreign keys on, a 10-second busy timeout and temporary tables in memory ([source][pragmas]).

- `NORMAL` keeps the database consistent, but recent commits [may be lost in a power cut][sqlite-sync]. `FULL` avoids that, and its cost should not matter for one writer.
- Keep `temp_store(MEMORY)`: it keeps temporary tables, which may hold Journal text, off the disk.

**Three facts for #5 and #16:**

- Full-text search is included. The docs suggest FTS5 needs a custom build ([docs][docs-driver]), but the driver's generated code for macOS, Windows and Linux is built with `SQLITE_ENABLE_FTS5` ([module][modernc-module]).
- I found no database encryption in the driver: its macOS arm64 code has neither SQLite's key function nor its codec option.
- It depends on an exact version of `modernc.org/libc`. PocketBase warns at startup if the two do not match ([source][modernc-check]). Update them together.

### CLI and packages

| Package | Role |
|---|---|
| root (`pocketbase.go`) | Flags, startup and shutdown |
| `core` | App, database, models, migration runner (about 22,000 lines without tests) |
| `apis` | HTTP routes and middleware |
| `migrations` | PocketBase's own migrations |
| `cmd` | `serve` and `superuser` commands |
| `plugins` | Optional: `migrate` and `update` commands, JavaScript support |
| `tools` | General helpers, such as the router and hooks |
| `ui` | UI source, built files and embedding |
| `examples/base` | The real `main` package for releases |

Everything is public because PocketBase is a library. Deer Dairy should use one `main` package and put the rest under `internal/`. Two boundaries are worth keeping: HTTP code separate from storage, and `ui` as its own small package.

**Commands.** `serve` must be typed; running the program alone does not start the server ([source][start-cmds]). Cobra, the command library, also has a trap: on Windows, a program opened from Explorer prints "This is a command line tool" and exits unless `MousetrapHelpText` is cleared ([source][cobra-win]). I found nothing in PocketBase that clears it. Go's `flag` package is enough for a few options.

**Development mode.** PocketBase guesses it from the program's path ([source][go-run]) and then prints SQL statements ([source][dev-flag]). Use an explicit flag, and never print SQL that contains Journal content.

## Changes since the pinned commit

I compared these files with v0.43.3 (commit `4149fda8`, from the new host):

- Unchanged: migration list, router, hook binding, embedding, `serve` command, driver settings, migration commands. The migration runner differs only in the order of its imports.
- Uploads follow the same steps, with an extra check of the record first.
- The import path is now `ganigeorgiev.com/pocketbase/pocketbase`.
- The driver is now v1.64.0.
- Requests with an unknown token are now rejected, not treated as anonymous.
- `CONTRIBUTING.md` now names Shablon instead of Svelte.

## Not verified

- Nothing was run. Failure behavior comes from reading the code, not from testing a failed migration or a crash.
- That the built UI is committed for the sake of Go library users is my inference; no source states it.
- That MIT code can be used in a GPL-3 program is widely accepted, but gnu.org did not respond, so I could not cite it.
- "I found no…" means a text search of the source, not proof.
- Whether an encrypting driver keeps `VACUUM INTO` copies encrypted. #5 or #19 should check.

[commit]: https://github.com/pocketbase/pocketbase/tree/7f2773ec234b62d0b80ca47c508397cb3d0da3ea
[readme-moved]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/README.md?plain=1#L1
[readme-warning]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/README.md?plain=1#L26-L28
[license]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/LICENSE.md
[settings-note]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/settings_query.go#L52-L57
[mig-struct]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_list.go#L9-L14
[mig-register]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_list.go#L61-L83
[mig-sort]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_list.go#L80-L82
[pb-import]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/pocketbase.go#L21
[mig-lists]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_runner.go#L14-L17
[mig-filename]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/plugins/migratecmd/migratecmd.go#L154
[mig-check]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_runner.go#L131-L136
[mig-up]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_runner.go#L122-L173
[mig-nested]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_runner.go#L129-L130
[mig-error]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_runner.go#L151-L160
[mig-side-effect]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/migrations/1717233556_v0.23_migrate.go#L62-L65
[mig-delete-note]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/migrations/1717233556_v0.23_migrate.go#L19
[mig-table]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_runner.go#L246-L263
[mig-down-cmd]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_runner.go#L68-L106
[mig-down]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/migrations_runner.go#L204-L215
[mig-nil-down]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/migrations/1778828400_normalize_indexes.go#L119
[mig-live-code]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/migrations/1763020353_update_default_auth_alert_templates.go#L17-L36
[tests-app]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/tests/app.go#L94-L127
[bootstrap]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/base.go#L412-L464
[bootstrap-mkdir]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/base.go#L422-L425
[execute]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/pocketbase.go#L180-L185
[serve-migrate]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/apis/serve.go#L66-L75
[main-fatal]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/examples/base/main.go#L123-L125
[update-backup]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/plugins/update/update.go#L264-L279
[router-doc]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/tools/router/router.go#L24-L51
[changelog-023]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/CHANGELOG_23_39.md?plain=1#L1135
[new-router]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/apis/base.go#L18-L57
[bind-example]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/apis/settings.go#L12-L22
[error-handler]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/tools/router/router.go#L161-L191
[hook-handler]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/tools/hook/hook.go#L10-L32
[hook-bind]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/tools/hook/hook.go#L59-L104
[route-unbind]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/tools/router/route.go#L45-L73
[app-interface]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/app.go#L28
[cors-default]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/cmd/serve.go#L55-L60
[ui-auth-store]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/ui/src/pb.js#L10-L14
[log-url]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/apis/middlewares.go#L392
[log-days]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/settings_model.go#L157-L160
[sec-headers]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/apis/middlewares.go#L285-L304
[installer]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/apis/installer.go#L31-L40
[serve-listen]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/apis/serve.go#L246-L263
[ui-readme]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/ui/README.md?plain=1#L4-L25
[changelog-037]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/CHANGELOG_23_39.md?plain=1#L273-L280
[contributing-svelte]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/CONTRIBUTING.md?plain=1#L65
[ui-index]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/ui/index.html#L7-L18
[tinymce]: https://github.com/pocketbase/pocketbase/tree/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/ui/public/libs/tinymce
[embed]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/ui/embed.go
[embed-no-ui]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/ui/embed_no_ui.go
[serve-ui]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/apis/serve.go#L83-L100
[csp]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/apis/serve.go#L25
[env-dev]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/ui/.env.development
[env-prod]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/ui/.env#L2
[ci-ui]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/.github/workflows/release.yaml#L33-L37
[no-store]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/apis/realtime.go#L62
[data-dir-default]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/pocketbase.go#L89-L93
[dir-consts]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/base.go#L40-L50
[record-path]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/record_model.go#L604-L612
[collection-path]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/collection_model.go#L469-L472
[file-upload]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/field_file.go#L344-L361
[file-rename]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/tools/filesystem/internal/fileblob/fileblob.go#L689-L707
[file-fail]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/field_file.go#L432-L452
[file-after]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/field_file.go#L392-L400
[file-name]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/tools/filesystem/file.go#L216-L235
[backup]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/backup_create.go#L28-L66
[go-mod]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/go.mod#L25
[goreleaser]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/.goreleaser.yaml#L11-L43
[dbconnect]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/base.go#L59-L60
[no-default-driver]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/db_connect_nodefaultdriver.go
[changelog-023-driver]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/CHANGELOG_23_39.md?plain=1#L1137-L1138
[pragmas]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/core/db_connect.go#L10-L22
[modernc-check]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/modernc_versions_check.go#L21-L28
[start-cmds]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/pocketbase.go#L165-L173
[go-run]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/tools/osutils/run.go#L10-L19
[dev-flag]: https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/pocketbase.go#L234-L239
[cobra-win]: https://github.com/spf13/cobra/blob/v1.10.2/command_win.go#L30-L41
[docs-driver]: https://pocketbase.io/docs/go-overview/#custom-sqlite-driver
[modernc-module]: https://proxy.golang.org/modernc.org/sqlite/@v/v1.60.1.zip
[vite-proxy]: https://vite.dev/config/server-options#server-proxy
[go-embed]: https://pkg.go.dev/embed#hdr-Directives
[go-userconfigdir]: https://pkg.go.dev/os#UserConfigDir
[go-request-pattern]: https://pkg.go.dev/net/http#Request
[sqlite-user-version]: https://sqlite.org/pragma.html#pragma_user_version
[sqlite-fk]: https://sqlite.org/pragma.html#pragma_foreign_keys
[sqlite-sync]: https://sqlite.org/pragma.html#pragma_synchronous
[sqlite-attach]: https://sqlite.org/lang_attach.html
[sqlite-wal]: https://sqlite.org/wal.html
