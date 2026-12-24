# Caddy: startup, shutdown and modules

Answers [#3](https://github.com/papito/deerdairy/issues/3). Feeds [#23](https://github.com/papito/deerdairy/issues/23) and the open questions about module boundaries and configuration.

**Sources.** Caddy's source at commit [`5d7ae8c`](https://github.com/caddyserver/caddy/tree/5d7ae8cad6598afddddab8fe68dcae058d67b0d6) (24 December 2026, unreleased) and its docs at [`fef9d0c`](https://github.com/caddyserver/website/tree/fef9d0c271efaaac54f69be5e75a360701150ac0). In the latest release, v2.11.9, the startup, shutdown, module and listener code cited here is the same, except where noted. Caddy was read, not run, so statements about its behaviour come from the code.

## Short answer

Caddy is a long-lived process built around one replaceable thing: the running configuration. Loading a configuration sets up and starts its modules. Unloading it stops them and runs their cleanup. The process can stay up with nothing loaded.

Deer Dairy needs the same shape, with an **unlocked session** in place of the configuration. The process starts, serves the lock screen and stays up. Unlock builds a session, Lock tears it down, and Quit is Lock followed by exit.

Four things do not carry over:

1. **Caddy overlaps old and new.** It starts the new configuration before stopping the old one, and cleans up the old one without waiting for its requests. A Journal must be open only once, and its key must outlive every request that uses it.
2. **Caddy's shutdown has no overall time limit** by default. A desktop app has about five seconds on Windows and may get no warning at all on macOS.
3. **Caddy listens for terminal signals.** An app with no window or terminal needs other ways to learn that the user is logging out.
4. **Caddy's module registry serves third-party plugins.** Deer Dairy has none, so plain Go interfaces are enough.

The most important consequence: a clean shutdown can never be guaranteed, so the Journal must survive being killed at any moment.

## Recommendations

The links in brackets lead to the evidence.

### Borrow

- **One object per unlocked session.** It owns the key, the open storage and the background jobs, and one call cleans it all up. Caddy ties every module to a [context whose cancellation runs all cleanup][ctx-cancel]. ([Modules](#5-modules))
- **Prepare first, publish last.** Build the whole session, then make it visible in one step. If anything fails, the user stays on the lock screen and nothing is half-open. ([Configuration](#1-configuration))
- **One path to exit.** The menu, the Quit button, signals and OS events all call the same function, which runs only once. A second request forces the exit. ([Signals](#3-signals-and-forced-exit))
- **Reply first, then shut down.** Caddy closes its admin server in the background so that the "stop" request still gets its answer. A Quit button needs the same. ([Shutdown](#4-graceful-shutdown))
- **Log to memory until the log file is open.** Early messages are then not lost. ([Startup](#2-startup-order-and-rollback))
- **Strict settings.** One JSON file, typed fields, documented defaults, and unknown fields reported as errors. ([Configuration](#1-configuration))
- **Compile-time interface checks,** such as `var _ Storage = (*FileStorage)(nil)`. ([Modules](#5-modules))

### Adapt

- **Startup order: use a fixed list and undo it in reverse.** Caddy starts and stops its apps in no fixed order, which is unsafe when storage depends on the key. ([Startup](#2-startup-order-and-rollback))
- **Cleanup: make it safe to call twice, and test it.** Caddy's core does not stop an app whose own start failed, and in v2.11.9 some cleanup callbacks never ran. ([Startup](#2-startup-order-and-rollback))
- **Draining: wait for requests and jobs before closing storage.** Copy Caddy's TLS module, which cancels its background work, waits for it, and only then allows cleanup. Do not copy its HTTP reload. ([Shutdown](#4-graceful-shutdown))
- **Grace period: set one limit for the whole shutdown,** below five seconds. ([Shutdown](#4-graceful-shutdown))
- **Saving settings: write a temporary file, sync it, then rename it.** Caddy's autosave overwrites the file in place and only logs a failure. ([Configuration](#1-configuration))
- **Bad settings: start anyway and explain the problem in the browser.** Caddy exits with code 1 and an error in the terminal, which someone who double-clicked the app would never see. ([Startup](#2-startup-order-and-rollback))
- **Second launch: ask before taking over.** On Windows, Caddy connects to an existing socket to see whether anyone answers. Do this on every OS, backed by an OS file lock on the data folder. The OS drops that lock when the process dies. ([Listeners](#6-listeners))
- **Local control requests: check `Host` and `Origin`, and allow only harmless actions.** Caddy's local API can stop the server without a password. A second launch should be able to say only "open the browser". ([Running instance](#7-talking-to-a-running-instance))

### Skip

- **Live configuration swaps** and everything that supports them: config adapters, edits by path, remote loading, file watching and the reload signal. Simple settings can apply at once, and the rest at the next start. ([Configuration](#1-configuration))
- **Listener handover.** The listener opens once and stays open. Do not set `SO_REUSEPORT`, which would let a second copy of the app share the port unnoticed. ([Listeners](#6-listeners))
- **The module registry,** string IDs, raw JSON per module, and loading by reflection. ([Modules](#5-modules))
- **PID files.** Caddy never reads its own, and a crash leaves a stale one behind. ([Running instance](#7-talking-to-a-running-instance))
- **Starting a background copy of itself.** `caddy start` does this, but on Windows the copy [still dies with the terminal][doc-start-win].

## Suggested sequences for #23

These are proposals drawn from the evidence, not decisions.

**Start**

1. Begin logging to memory. Find the data folder and take the OS file lock on it. If another copy holds it, ask that copy to open the browser, then exit.
2. Read the settings. If they are invalid, use defaults and remember the error.
3. Open the log file and write out the buffered messages.
4. Open the listener on the loopback address.
5. Serve the lock screen, then open the browser.

Nothing here needs the Passphrase, so everything these steps read must be stored unencrypted.

**Unlock**

1. Derive the key from the Passphrase.
2. Open the storage and check it. Run migrations if needed.
3. Start the background jobs.
4. Publish the session in one step.

If any step fails, undo the earlier ones in reverse, erase the key and stay locked.

**Lock**

1. Tell open tabs, and give them a moment to save unsent text.
2. Refuse new Journal requests and cancel the session's background jobs.
3. Wait for running requests and jobs, up to a limit.
4. Close the storage, erase the key and show the lock screen.

Go cannot stop a goroutine from outside. If the limit passes, exiting the process is the only sure way to drop the key.

**Quit**

1. Reply to the request that asked for it, if there was one.
2. Lock, then close the listener and exit.
3. Force the exit if the user asks again or the limit passes.

The lock and quit requests must not count as running requests, or they would wait for themselves.

## Evidence

### 1. Configuration

**Loading.** Caddy's native format is one JSON document. Other formats, including the Caddyfile, are [converted to JSON first][load-config]. The core understands only a few top-level fields, such as `admin` and `logging`. It keeps the settings of each app as [raw JSON][config-struct] until that app decodes them. The docs say the core [knows only how to call `Start()` and `Stop()`][arch-core] on an app.

**Checking.** Decoding [rejects unknown fields][strict-json]. Each module may then set itself up and [check its own settings][lifecycle-ifaces]. `caddy validate` runs the same setup [without starting anything][validate], so the docs warn authors to [avoid expensive work during setup][doc-provision].

**Swapping.** A change goes through these steps, [under one mutex][change-config]:

1. Edit an in-memory copy, encode it, and stop if nothing changed.
2. Decode it, then set up and start the new configuration.
3. [Replace the current pointer, then stop the old configuration][swap].
4. Save the new configuration to disk for `--resume`.

If step 2 fails, the old configuration keeps running and the in-memory copy is [restored][restore]. The docs describe configurations as [immutable units][arch-config]: all of it is replaced or none of it.

**Saving.** The autosave uses [`os.WriteFile`, and a failure is only logged][autosave]. Elsewhere, Caddy replaces a file safely with a [temporary file, sync and rename][atomic]. The autosave holds the full configuration in plain text, protected only by file permissions.

**For Deer Dairy.** Caddy's split between fields the core reads early and fields left to their owner suggests two places for settings:

- An unencrypted file for what is needed before unlock, such as the port, the log level and the location of the Journal.
- The encrypted Journal for everything else, including anything private or security-related. Other programs can edit an unencrypted file, so an auto-lock delay stored there could be switched off.

Strict decoding also means that an older version of the app would reject settings written by a newer one. The upgrade design needs to allow for this.

### 2. Startup order and rollback

`caddy run` [traps signals, buffers its logs, reads the configuration, writes the PID file, and loads the configuration][cmd-run]. Loading then runs in this order:

1. [Open the logs][prov-logs]. This also [writes out the buffered messages][flush].
2. [Set up storage][prov-storage].
3. [Start the new admin endpoint][prov-admin], and stop the old one in the background.
4. [Set up every app][prov-apps].
5. [Start every app][start-apps].
6. [Finish remote administration and remote loading][finish].

**What is undone.** If setup fails, Caddy [cancels the new context][prov-rollback], which cleans up every module set up so far. If one app fails to start, Caddy [stops the apps that had already started][start-apps] and then does the same. On the first load, the process [exits with code 1][initial-fail].

**What is not undone, or only partly:**

- **The admin endpoint.** It is replaced in step 3, before the apps are set up. The rollback code does not restore it, so a failure in step 4 or 5 leaves the endpoint of the rejected configuration in place. The API docs say the old configuration is [rolled back][doc-load] and do not mention this case.
- **Apps the core does not stop.** It does not call `Stop()` on the app that failed, or on any app if [step 6 fails][late-fail]. The HTTP app copes by [calling `Stop()` from its own cleanup][http-cleanup].
- **Cleanup callbacks.** In v2.11.9, callbacks registered with `OnCancel` were added to a copy of the context and never ran. This was [fixed after that release][oncancel-fix], and callbacks now [run exactly once][oncancel].

**Order.** Caddy keeps its apps in a Go map and loops over it to [start][start-apps] and [stop][stop-apps] them. Go [does not specify the order][go-map]. Setup handles dependencies separately: an app that asks for another one [causes it to be set up first][ctx-app].

### 3. Signals and forced exit

| Event | macOS and Linux | Windows |
|---|---|---|
| Ctrl+C | [Graceful; a second one exits at once with code 2][sigint] | Same |
| `SIGTERM` | [Graceful][sigposix] | [Not handled][signonposix] |
| `SIGQUIT` | [Exits at once with code 2, after releasing storage locks][sigposix] | Not handled |
| `SIGHUP`, `SIGUSR2` | [Logged and ignored][sigposix] | Not handled |
| `SIGUSR1` | [Reloads the configuration file][sigposix] | Not handled |
| Service manager stops it | `SIGTERM`, as above | [Graceful, through the Windows service API][winservice] |
| Terminal window closed | `SIGHUP`, so ignored | [Killed without cleanup][doc-start-win] |

The last Windows entry follows from how Go works. It reports a closed console, a logoff or a shutdown as [`SIGTERM`][go-signal-win], but only to programs that [asked for that signal][go-ctrlhandler]. On Windows, Caddy asks only for Ctrl+C and Ctrl+Break.

**Exit codes** are [0 for success, 1 for a failed start, 2 for a forced exit and 3 for a failed shutdown][exit-codes].

**Forcing an exit after `SIGTERM` is awkward.** Caddy runs that shutdown [inside the loop that reads signals][sigposix], so a later `SIGQUIT` waits until the apps have stopped. Ctrl+C has its own counter, so it takes two presses. Deer Dairy should run the shutdown in its own goroutine and treat any second request as a forced exit.

**What an app without a window or terminal must handle instead:**

- **Windows** sends logoff and shutdown notices to windows, not consoles, once a program [loads `user32.dll` or `gdi32.dll`][ms-ctrl]. Apps with no visible window are [ended after five seconds][ms-vista] if they do not respond. Microsoft also advises apps to [save data often][ms-endsession] rather than at shutdown.
- **macOS** sends background processes a Quit Apple event, then [kills them without waiting for a reply][apple-term]. That document is archived and dates from 2016, so current behaviour needs testing.

[#8](https://github.com/papito/deerdairy/issues/8) covers how a Go program receives these events.

### 4. Graceful shutdown

Every graceful exit, whether from a signal, the Windows service manager or the admin API, goes through [one function][exit-process]. It:

1. Sets a flag so that it runs only once, and tells the service manager.
2. Stops the apps and cleans up all modules.
3. Releases storage locks and removes the PID file.
4. Closes the admin endpoints in the background, waiting [up to 10 seconds for each][stop-admin], then exits.

Step 4 runs in the background so that a `POST /stop` request [gets its reply][exit-process].

**Grace period.** The HTTP app stops accepting connections and waits for active requests. The default wait is [unlimited][grace-doc], and the exit function sets no limit of its own. The official Linux package relies on systemd instead, with a [five-second stop limit][systemd-unit].

**After the grace period.** The docs say connections are then [forcefully terminated][doc-grace]. For HTTP/1 and HTTP/2, the code only [logs the timeout][http-stop]. Go's `Shutdown` [returns at the deadline without closing active connections][go-shutdown], so what ends them is the process exiting. An app that locks but keeps running would not get that for free.

**Exit and reload differ.** On exit, the HTTP app [waits for requests to finish][http-wait]. On a reload it does not, yet Caddy [cleans up the old modules][stop-apps] straight away. Old requests may therefore still be running while their modules are cleaned up. For a Journal, that would mean closing the storage or erasing the key during a save.

The TLS app shows the safer order. It [cancels its background work, waits for it to finish, and only then returns][tls-stop], so nothing uses the storage during cleanup.

**Open tabs.** `Shutdown` waits for any request still in progress and [ignores WebSockets][go-shutdown]. If the UI keeps a connection open for live updates, that connection must be ended first or Quit will hang until the limit. Go offers [`RegisterOnShutdown`][go-onshutdown] for this.

### 5. Modules

**Registration.** A package registers its modules in `init()`, into a [global map keyed by a string ID][register]. Importing the package is what plugs it in. Caddy's [`main.go`][main] is little more than a list of imports. This lets users build custom versions without changing Caddy's code.

**Lifecycle.** For each module, the core [creates an instance, decodes its JSON, calls `Provision`, then calls `Validate`][load-module]. Each method is optional. If either call fails, the core runs `Cleanup` at once, so `Cleanup` must cope with [partial setup][lifecycle-ifaces]. Otherwise `Cleanup` runs when the [context is cancelled][ctx-cancel].

**What the core knows.** It returns each loaded module as an untyped value. The parent then converts it to the [interface it expects][doc-namespaces]. A mistake shows up only at run time, which is why the docs recommend [compile-time checks][doc-guards].

**Where the boundary leaks:**

- The core cannot import the TLS package, so it [works around that and copies one of its interfaces][admin-identity]. A comment there calls part of this "pretty hacky".
- The `/load` endpoint is a module only [to avoid an import cycle][load-module-cycle].
- The core depends directly on the [certificate library's storage type][config-struct].

**For Deer Dairy.** Keep the idea of small interfaces at the points where parts really differ, such as storage or speech to text. Build the parts explicitly in `main`, in order, so the compiler checks the wiring. If plugins are ever wanted, a registry can be added behind the same interfaces.

### 6. Listeners

**Opening.** The HTTP app opens its listeners [when it starts][http-start], not during setup. Each listener is served in its own goroutine.

**Handover.** Old and new configurations [can hold the same address at once][listen-doc]:

- **macOS and Linux, TCP:** each opens its own socket with [`SO_REUSEPORT`][reuseport].
- **macOS and Linux, Unix sockets:** the [socket is duplicated][unix-reuse] and counted.
- **Windows:** both share one real listener through [wrappers][fake-close]. "Closing" a wrapper only stops its own accept loop. The real listener closes with the last user.

**Side effects of `SO_REUSEPORT`.** On Linux, [any process of the same user][man-reuseport] that sets it can share the port. A small test on macOS 27.2.1 showed the same: a second process could bind the port when both set the option, and was refused when neither did. Without the option, a busy port is a clear sign that something else is using it.

**Leftover Unix sockets.** On macOS and Linux, Caddy [deletes an existing socket file][unix-unlink] without checking whether another process is using it. On Windows, it [tries to connect first][win-probe], and refuses to continue if something answers.

### 7. Talking to a running instance

**The admin API.** `caddy stop` and `caddy reload` send [ordinary HTTP requests][admin-request] to the running process, by default at `localhost:2019`. The command finds the address from a [flag, then the configuration file, then the default][admin-address]. If the user changed the address, the command must be told.

**Protection.** The local endpoint has no password. It [checks the `Host` header, checks `Origin` on browser requests, and refuses WebSockets and `no-cors` requests][admin-checks]. That stops web pages, not other local programs. The docs advise a [Unix socket with restricted permissions][doc-api-tip] if untrusted code runs on the machine, and Caddy makes such sockets [writable only by their owner][socket-mode] by default. [#22](https://github.com/papito/deerdairy/issues/22) should consider the same checks.

**Knowing that startup worked.** `caddy start` launches `caddy run` as a child and [gives it 32 random bytes][cmd-start]. The child sends them back over a loopback connection [once it is serving][pingback]. The parent therefore reports success only when it is true. Deer Dairy runs as one process, so it needs only the principle: open the browser after the listener is ready.

**Second instance.** The code read here has no check for one. The PID file is [written][pidfile] and later removed, but never read.

## Not verified

- Caddy's behaviour at run time, including the admin endpoint left behind after a failed load.
- What macOS 27 does to a background Go process at logout. Apple's document is from 2016.
- Whether a Go program built without a console gets any notice from Windows before it is ended.
- Whether `SO_REUSEPORT` lets different users share a port on macOS. The test used one user.

## Questions this raises

1. If a request or job is still running when the lock limit passes, should the app wait, or exit to protect the key? An alternative is to run the unlocked session in a child process, so that Lock ends that process. The key is then certain to be gone, at the cost of a second process and communication between the two.
2. When the Journal locks itself, what happens to text that is only in the browser? The server cannot encrypt it once the key is gone.
3. Which settings are safe to keep unencrypted, and does the auto-lock delay belong with them?
4. If the usual port is taken by another program, should the app pick a different one or report the problem? A changing port breaks bookmarks.
5. If the settings file is damaged, should the app start with defaults? It might then look for the Journal in the wrong place.

[load-config]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/cmd/main.go#L145-L241
[config-struct]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L68-L101
[arch-core]: https://github.com/caddyserver/website/blob/fef9d0c271efaaac54f69be5e75a360701150ac0/src/docs/markdown/architecture.md?plain=1#L58-L68
[arch-config]: https://github.com/caddyserver/website/blob/fef9d0c271efaaac54f69be5e75a360701150ac0/src/docs/markdown/architecture.md?plain=1#L148-L156
[strict-json]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/modules.go#L338-L350
[lifecycle-ifaces]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/modules.go#L288-L317
[validate]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L742-L750
[doc-provision]: https://github.com/caddyserver/website/blob/fef9d0c271efaaac54f69be5e75a360701150ac0/src/docs/markdown/extending-caddy.md?plain=1#L179
[change-config]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L158-L276
[swap]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L362-L375
[restore]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L245-L265
[autosave]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L377-L400
[atomic]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/cmd/commandfuncs.go#L869-L924
[cmd-run]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/cmd/commandfuncs.go#L189-L294
[prov-logs]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L523-L530
[flush]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/logging.go#L204-L209
[prov-storage]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L539-L562
[prov-admin]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/admin.go#L369-L460
[prov-apps]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L564-L582
[start-apps]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L430-L466
[finish]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L593-L678
[late-fail]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L430-L477
[prov-rollback]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L498-L521
[initial-fail]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/cmd/commandfuncs.go#L280-L284
[doc-load]: https://github.com/caddyserver/website/blob/fef9d0c271efaaac54f69be5e75a360701150ac0/src/docs/markdown/api.md?plain=1#L65
[http-cleanup]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/modules/caddyhttp/app.go#L923-L931
[oncancel-fix]: https://github.com/caddyserver/caddy/commit/48bf07591af0e8ef9cd3f5b50f3a4d8f5e5ae517
[oncancel]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/context.go#L103-L146
[stop-apps]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L712-L740
[go-map]: https://go.dev/ref/spec#For_range
[ctx-app]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/context.go#L539-L569
[sigint]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/sigtrap.go#L34-L60
[sigposix]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/sigtrap_posix.go#L30-L87
[signonposix]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/sigtrap_nonposix.go#L15-L19
[winservice]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/service_windows.go#L26-L67
[go-signal-win]: https://github.com/golang/go/blob/go1.26.0/src/os/signal/doc.go#L211-L225
[go-ctrlhandler]: https://github.com/golang/go/blob/go1.26.0/src/runtime/os_windows.go#L1014-L1037
[exit-codes]: https://github.com/caddyserver/website/blob/fef9d0c271efaaac54f69be5e75a360701150ac0/src/docs/markdown/command-line.md?plain=1#L714-L723
[ms-ctrl]: https://github.com/MicrosoftDocs/Console-Docs/blob/5c46b8d1579738ee9a6a442eb0b120f318470569/docs/setconsolectrlhandler.md?plain=1#L84-L88
[ms-vista]: https://github.com/MicrosoftDocs/win32/blob/bc82a65f74ef2c4f2f44a3d7db5f7cfebfdc3583/desktop-src/Shutdown/shutdown-changes-for-windows-vista.md?plain=1#L17-L18
[ms-endsession]: https://github.com/MicrosoftDocs/win32/blob/bc82a65f74ef2c4f2f44a3d7db5f7cfebfdc3583/desktop-src/Shutdown/wm-endsession.md?plain=1#L77-L79
[apple-term]: https://developer.apple.com/library/archive/documentation/MacOSX/Conceptual/BPSystemStartup/Chapters/Lifecycle.html
[exit-process]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddy.go#L752-L837
[doc-start-win]: https://github.com/caddyserver/website/blob/fef9d0c271efaaac54f69be5e75a360701150ac0/src/docs/markdown/command-line.md?plain=1#L512
[doc-grace]: https://github.com/caddyserver/website/blob/fef9d0c271efaaac54f69be5e75a360701150ac0/src/docs/markdown/caddyfile/options.md?plain=1#L416-L421
[stop-admin]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/admin.go#L777-L793
[grace-doc]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/modules/caddyhttp/app.go#L137-L143
[systemd-unit]: https://github.com/caddyserver/dist/blob/509c30cecd3cbc4012f6b1cc88d8f3f000fb06e4/init/caddy.service
[http-stop]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/modules/caddyhttp/app.go#L784-L802
[go-shutdown]: https://github.com/golang/go/blob/go1.26.0/src/net/http/server.go#L3130-L3186
[http-wait]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/modules/caddyhttp/app.go#L882-L902
[tls-stop]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/modules/caddytls/tls.go#L504-L519
[go-onshutdown]: https://github.com/golang/go/blob/go1.26.0/src/net/http/server.go#L3188-L3197
[register]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/modules.go#L130-L161
[main]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/cmd/caddy/main.go#L15-L42
[load-module]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/context.go#L401-L512
[ctx-cancel]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/context.go#L70-L101
[doc-namespaces]: https://github.com/caddyserver/website/blob/fef9d0c271efaaac54f69be5e75a360701150ac0/src/docs/markdown/extending-caddy.md?plain=1#L90-L96
[doc-guards]: https://github.com/caddyserver/website/blob/fef9d0c271efaaac54f69be5e75a360701150ac0/src/docs/markdown/extending-caddy.md?plain=1#L211-L235
[admin-identity]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/admin.go#L468-L503
[load-module-cycle]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/caddyconfig/load.go#L36-L46
[http-start]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/modules/caddyhttp/app.go#L571-L635
[listen-doc]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/listeners.go#L115-L134
[reuseport]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/listen_unix.go#L146-L157
[unix-reuse]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/listen_unix.go#L42-L90
[fake-close]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/listen.go#L88-L191
[man-reuseport]: https://man7.org/linux/man-pages/man7/socket.7.html
[unix-unlink]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/listen_unix.go#L95-L105
[win-probe]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/listen_reuseUnixSocket_windows.go#L57-L88
[admin-request]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/cmd/commandfuncs.go#L352-L409
[admin-address]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/cmd/commandfuncs.go#L1032-L1080
[admin-checks]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/admin.go#L848-L922
[doc-api-tip]: https://github.com/caddyserver/website/blob/fef9d0c271efaaac54f69be5e75a360701150ac0/src/docs/markdown/api.md?plain=1#L9-L15
[socket-mode]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/internal/sockets.go#L53-L55
[cmd-start]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/cmd/commandfuncs.go#L60-L171
[pingback]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/cmd/commandfuncs.go#L296-L319
[pidfile]: https://github.com/caddyserver/caddy/blob/5d7ae8cad6598afddddab8fe68dcae058d67b0d6/admin.go#L1485-L1495
