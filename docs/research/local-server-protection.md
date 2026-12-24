# Protecting the local server

Research for [#6](https://github.com/papito/deerdairy/issues/6). It feeds [#22](https://github.com/papito/deerdairy/issues/22) (who can reach the local server) and [#10](https://github.com/papito/deerdairy/issues/10) (what the encryption must protect against).

Sources were read on 2026-12-24, when the stable browsers were Chrome 159, Firefox 162 and Safari 27.3. Source code links are pinned to a commit. Anything marked **Unverified** was not confirmed in a primary source.

## Short answer

Listening on `127.0.0.1` keeps other computers out. It does not keep out websites open in the user's browser, other programs, or other accounts on the same computer.

| Who | How they reach the Journal | Established defense | What stays exposed |
| --- | --- | --- | --- |
| Other websites | The browser sends their requests to `127.0.0.1`. With DNS rebinding they can also read the replies. | Check `Host`, check `Sec-Fetch-Site`, and require a secret in a request header | A site can open our page in a tab, but not read it. It may be able to tell that Deer Dairy is running. |
| Other programs, same account | Connect to the port directly. No browser rule applies, and every header can be faked. | A session secret stops casual access | A program running as the user can read the user's files, log keys or replace the app. No local app can prevent that. |
| Other OS accounts | The loopback address is shared by all accounts, so they can also connect | The same session secret, plus owner-only files | They can see the port, and take it over once Deer Dairy quits |
| Browser extensions | An extension allowed on the page reads it, including the Passphrase as it is typed | None on the server side | Everything on screen, for as long as the extension has access |

## Recommendations

For #22:

1. **Make the Passphrase unlock one session, not the whole server.** If "unlocked" is a server-wide state, any program that connects afterwards can read the Journal. Only the session that sent the Passphrase should get plaintext.
2. **Send the session secret in an `Authorization` header, not a cookie.** Cookies are shared between all ports on `127.0.0.1`. Keep the secret in `sessionStorage`, and make it worthless on the server when the Journal locks or the app quits.
3. **Reject any request whose `Host` is not exactly `127.0.0.1:<our port>`.** This is the standard defense against DNS rebinding. Go has no built-in check for it.
4. **On every API request, including `GET`, require `Sec-Fetch-Site: same-origin`.** Go's `http.CrossOriginProtection` is a useful second layer, but it lets every `GET` through.
5. **Start the browser with a one-time token in the URL fragment**: `http://127.0.0.1:<port>/#<token>`. It works once, expires within about a minute, and grants only the right to try a Passphrase or, on first run, to create the Journal.
6. **Let the operating system pick a random port, bind only `127.0.0.1`, and use that address in the URL**, not `localhost`.
7. **Stay on plain HTTP.** HTTPS on localhost costs more than it gives here.
8. **Send a strict set of headers** on every response (listed [below](#response-headers)), with no CORS headers and no WebSockets.
9. **Keep Journal content out of the places browsers save things**: URLs, page titles, form restore, browser storage and the HTTP cache.

For #10, state plainly that:

- the encryption protects the Journal on disk while it is locked;
- while it is unlocked, a program running as the user, or an extension allowed on the page, can read what the user can read;
- an Export and a downloaded attachment are ordinary unencrypted files.

## Other websites

### Cross-site requests

A website cannot normally read a reply from another origin, but it can send requests, and sending is enough to do damage. [webpack-dev-server](https://github.com/webpack/webpack-dev-server/security/advisories/GHSA-f5vj-f2hx-8m93) let any website trigger actions with a plain `GET` (CVE-2026-14620).

The defenses, strongest first:

- **A secret in a request header.** `Authorization` is not on the list of [headers a site may send without permission](https://fetch.spec.whatwg.org/#cors-safelisted-request-header), so the browser asks our server first. We never agree.
- **Fetch Metadata.** Browsers add `Sec-Fetch-Site`, which says where a request came from. Scripts cannot set it. The browser sends it only to [potentially trustworthy URLs](https://w3c.github.io/webappsec-fetch-metadata/), and `http://127.0.0.1` [counts as one](https://w3c.github.io/webappsec-secure-contexts/#is-origin-trustworthy). The source confirms this for [Chromium](https://github.com/chromium/chromium/blob/9634207bf3029a99bfbd7b590bdbb114bbbddc05/services/network/sec_header_helpers.cc#L293-L298), [Firefox](https://github.com/mozilla-firefox/firefox/blob/d3afe0fae96bc8cba019db843c74cc3178fdeb05/dom/security/SecFetch.cpp#L386-L390) and [WebKit](https://github.com/WebKit/WebKit/blob/10475defd5fd6d7b7fe17a7279cd3245f7a8e8c5/Source/WebCore/loader/cache/CachedResourceLoader.cpp#L745-L763).
- **`Origin`.** This is the older check. Compare it to our own origin when it is present.
- **`SameSite` cookies.** These are weaker here than on the web. A "site" [ignores the port](https://html.spec.whatwg.org/multipage/browsers.html#same-site), so a page on `127.0.0.1:9999` is the same site as ours, and `SameSite=Strict` does not stop it. `Sec-Fetch-Site` does tell them apart: it says `same-site`, not `same-origin`.

Go's [`CrossOriginProtection`](https://pkg.go.dev/net/http#CrossOriginProtection) (since [Go 1.25](https://go.dev/doc/go1.25)) checks `Sec-Fetch-Site`, then falls back to comparing `Origin` with `Host`. I ran it on Go 1.27.5 with made-up requests:

| Request | Allowed? |
| --- | --- |
| `POST` from another website | No |
| `POST` from another port on `127.0.0.1` | No |
| `GET` from another website | **Yes**, by design |
| `POST` after DNS rebinding | **Yes** |
| `POST` from a program with no browser headers | **Yes**, by design |

A WebSocket starts with a `GET`, so this helper does not cover it. Vite was open to any website partly because it [did not check `Origin` on WebSockets](https://github.com/vitejs/vite/security/advisories/GHSA-vg6x-rcgg-rjx6) (CVE-2025-24010). Deer Dairy can use `fetch` and avoid the problem.

### DNS rebinding

The attacker's page loads from `evil.example`, then its DNS record changes to `127.0.0.1`. To the browser, our server is now `evil.example`, so the page may read every reply. `Origin` and `Host` match each other, and `Sec-Fetch-Site` is missing because `http://evil.example` is not a trustworthy URL. That is why Go's helper lets it through.

The fix is to check `Host` against a short list. The [NCC Group advisory on Ollama](https://www.nccgroup.com/research-blog/technical-advisory-ollama-dns-rebinding-attack-cve-2024-28224/) recommends this and warns against relying on DNS filtering. A secret held in our page's storage also helps, because the attacker's page is a different origin and cannot read it. The `Host` check still matters for the requests that come before that secret exists. The browser rules below also help, because they [check the address actually connected to](https://wicg.github.io/local-network-access/#dns-rebinding).

### Browser rules for local network access

Browsers now ask the user before a public website may connect to this computer. This helps, but it is not a defense to build on. The [specification](https://wicg.github.io/local-network-access/) itself says local servers must still protect themselves.

| Browser | State |
| --- | --- |
| Chrome | [On since 142](https://chromestatus.com/feature/5152728072060928). Loopback got its own permission in 145. WebSockets are covered since 147. |
| Firefox | On for Strict tracking protection [since 147](https://www.firefox.com/en-US/firefox/147.0/releasenotes/), and [rolling out to everyone since 151](https://www.firefox.com/en-US/firefox/151.0/releasenotes/). It is on by default in the [162 source](https://github.com/mozilla-firefox/firefox/blob/FIREFOX_162_0_RELEASE/modules/libpref/init/StaticPrefList.yaml). |
| Safari | Not on. WebKit has the code, but it is [off by default](https://github.com/WebKit/WebKit/blob/10475defd5fd6d7b7fe17a7279cd3245f7a8e8c5/Source/WTF/Scripts/Preferences/UnifiedWebPreferences.yaml#L4146-L4154). Safari does treat requests from an HTTPS page to `http://127.0.0.1` [as mixed content](https://bugs.webkit.org/show_bug.cgi?id=171934), but plain HTTP pages are not limited by that. |

Gaps that remain even where it is on:

- Opening our address in a tab or popup is not covered. The specification notes that Chromium checks only iframe navigations, and Firefox [exempts top-level navigation](https://github.com/mozilla-firefox/firefox/blob/d3afe0fae96bc8cba019db843c74cc3178fdeb05/modules/libpref/init/StaticPrefList.yaml#L16539-L16544).
- Requests from one local server to another are not covered.
- Firefox [skips the check](https://github.com/mozilla-firefox/firefox/blob/d3afe0fae96bc8cba019db843c74cc3178fdeb05/modules/libpref/init/StaticPrefList.yaml#L16560-L16565) for pages served from the local network.
- The user can click Allow.

Deer Dairy's own page is not affected, because it is already on the loopback address.

## Other programs on the same account

Any program can connect to the port and send whatever headers it likes. A session secret means a simple `curl` gets nothing, which is worth having.

It is not a real barrier to malware. Chromium's [security FAQ](https://github.com/chromium/chromium/blob/9634207bf3029a99bfbd7b590bdbb114bbbddc05/docs/security/faq.md#L482-L498) says there is "no way for Chrome (or any application) to defend against" someone who "can run software with the privileges of your operating system user account."

Two smaller points:

- On Windows, another program under the same account [can take over a port](https://learn.microsoft.com/en-us/windows/win32/winsock/using-so-reuseaddr-and-so-exclusiveaddruse) unless the server sets `SO_EXCLUSIVEADDRUSE`. Go [does not set it](https://github.com/golang/go/blob/e4ef5a2941fbe65c5157153d13fd6fcc334d6ed0/src/net/sockopt_windows.go#L27-L35). We can, through `net.ListenConfig.Control`.
- Docker Desktop containers can [reach services on the host](https://docs.docker.com/desktop/features/networking/networking-how-tos/) through `host.docker.internal`. **Unverified:** whether this includes services bound only to `127.0.0.1`. The session secret covers it either way.

## Other accounts on the same computer

A program on any account can connect to a loopback port, and the connection does not say which account it came from. Jupyter treats this as a real risk: it [changed how it opens the browser](https://github.com/jupyter/notebook/pull/4260) because other users could see its token and use it.

- **Guessing the Passphrase.** Another account can send guesses unless unlocking also needs the launch token. The slow key derivation and a limit on attempts are the backup.
- **First run.** Before a Journal exists, whoever connects first could create it and choose the Passphrase. The launch token must cover this too.
- **Taking the port.** On Linux, sharing a port [requires the same account](https://man7.org/linux/man-pages/man7/socket.7.html). On Windows, the default blocks other accounts. **Unverified:** the same case on macOS. Once Deer Dairy quits, anyone can take the port on any system.
- **Impersonation.** If an old tab is reloaded after that, a fake page could ask for the Passphrase. A page that loses its server should clear itself and tell the user to reopen Deer Dairy from its icon. This reduces the risk but does not remove it.
- **Listening in.** Capturing loopback traffic needs [`CAP_NET_RAW`](https://man7.org/linux/man-pages/man7/packet.7.html) on Linux. On the Mac I checked, `/dev/bpf0` is readable only by root. **Unverified:** Windows, and machines where a capture tool has loosened this.

An alternative is to look up which account owns each incoming connection. Linux lists it in [`/proc/net/tcp`](https://man7.org/linux/man-pages/man5/proc_pid_net.5.html). It needs separate code for each system, and none of the apps examined here do it. I would leave it out of v1.

## Browser extensions

- Content scripts can [read and change the page](https://developer.chrome.com/docs/extensions/develop/concepts/content-scripts). That includes entries and the Passphrase field.
- CSP does not help. The [CSP specification](https://w3c.github.io/webappsec-csp/#extensions) says a policy should not interfere with extensions.
- `SameSite=Strict` does not help. Chrome treats requests from an extension with access to a site [as same-site](https://developer.chrome.com/docs/extensions/develop/concepts/storage-and-cookies).
- Requiring `Sec-Fetch-Site: same-origin` blocks an extension's own background requests in Chromium, which are [sent as `none`](https://github.com/chromium/chromium/blob/9634207bf3029a99bfbd7b590bdbb114bbbddc05/services/network/sec_header_helpers.cc#L109-L135). The extension can still act through the page.

Only the user can limit this, by [restricting an extension's site access](https://support.google.com/chrome_webstore/answer/2664769), using a private window where extensions are off unless allowed, or keeping a separate browser profile. The dedicated window that the map leaves open for later could avoid this, if it does not load the user's extensions.

## The first page load

The page itself holds no secrets, so anyone may load it. What needs proof is the first API call.

1. The Go program creates a random one-time token and opens `http://127.0.0.1:<port>/#<token>`.
2. The page reads the token, removes it from the address bar, and sends it back in a `POST`.
3. The server uses the token up and returns a session secret. The session is still locked.
4. The user enters the Passphrase. If it is right, that session is unlocked and gets a new secret.

Where the launch token can leak, and why this limits the damage:

| Place | What happens |
| --- | --- |
| Program arguments | Opening a browser usually means running `open <url>` or `xdg-open <url>`. Any account can read arguments [on Linux by default](https://man7.org/linux/man-pages/man5/proc.5.html). macOS [limits direct reads](https://github.com/apple-oss-distributions/xnu/blob/f6217f891ac0bb64f3d375211650a4c1ff8ca1ea/bsd/kern/kern_sysctl.c#L1446-L1454) to the same account or root, but `ps` runs as root and shows every account's processes (seen on one Mac). **Unverified:** Windows. |
| Browser history | The address may be saved before the page removes the token. By the time anyone reads it, the token has been used up or has expired. |
| Server logs and `Referer` | A fragment is [never sent to a server](https://www.rfc-editor.org/rfc/rfc9110#section-7.1) or [included in `Referer`](https://www.rfc-editor.org/rfc/rfc9110#section-10.1.3). A `?token=` query is. |

If another account steals the token and uses it first, it gets a locked session and nothing to read. On first run it could create the Journal itself. Either way the user's own tab fails, so they would notice before writing anything. That makes the simple approach good enough.

The stricter alternative is Jupyter's: write a small HTML file that only the user can read, and open that, so the token never appears in the arguments. It has a cost. Jupyter's own [setting for it](https://github.com/jupyter-server/jupyter_server/blob/db93ba3c9272b81655b5a70b42e29035a68d5fc6/jupyter_server/serverapp.py#L1402-L1418) warns that it can fail on WSL and Chromebooks, and browsers installed as snaps [cannot read hidden folders](https://snapcraft.io/docs/reference/interfaces/home-interface/).

## Session secret: header or cookie

Cookies [do not provide isolation by port](https://www.ietf.org/archive/id/draft-ietf-httpbis-rfc6265bis-22.txt) (section 8.5). The browser would send our cookie to any other server the user visits on `127.0.0.1`, including one run by another account. The specification says not to use cookies for sensitive data in this situation. The `__Host-` prefix does not fix it, because it also ignores ports.

Chrome has a plan to [tie cookies to their port](https://chromestatus.com/feature/4945698250293248), but it is [still off by default](https://github.com/chromium/chromium/blob/9634207bf3029a99bfbd7b590bdbb114bbbddc05/net/base/features.cc#L504).

| | `Authorization` header with `sessionStorage` | `HttpOnly`, `SameSite=Strict` cookie |
| --- | --- | --- |
| Reaches other local ports | No | Yes |
| Sent automatically by the browser | No, so cross-site requests carry nothing | Yes |
| Readable by injected script | Yes | No, though that script could still use the session |
| Images and downloads | Must be loaded with `fetch` and shown as `blob:` URLs | Work directly |
| New tab | Starts without a session | Shares the session |

The header is the better fit. If large media files turn out to be a problem, add a narrow cookie for attachments only.

## Response headers

```text
Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self';
  img-src 'self' blob:; media-src 'self' blob:; connect-src 'self'; font-src 'self';
  form-action 'none'; base-uri 'none'; frame-ancestors 'none'
Cache-Control: no-store
X-Content-Type-Options: nosniff
Referrer-Policy: no-referrer
Cross-Origin-Resource-Policy: same-origin
Cross-Origin-Opener-Policy: same-origin
```

- **CSP** is the safety net if an entry, tag or file name is ever rendered as HTML. It blocks injected scripts and limits where data can be sent. It is not a complete barrier: a script that does run could still navigate the page to another site.
- **`Cross-Origin-Resource-Policy`** stops other sites from embedding our responses. webpack-dev-server added it after [relying on `Sec-Fetch-*` alone](https://github.com/webpack/webpack-dev-server/security/advisories/GHSA-79cf-xcqc-c78w) failed (CVE-2026-6402).
- **`Cross-Origin-Opener-Policy`** cuts the link to a site that opens our page in a popup.
- **Attachments** need more care, because an HTML or SVG file opened on our origin could run as part of the app. Serve them with `Content-Disposition: attachment` and `Content-Security-Policy: sandbox`. Jupyter had this flaw [as recently as 2026](https://github.com/jupyter-server/jupyter_server/security/advisories/GHSA-fcw5-x6j4-ccmp) (CVE-2026-44727).

## Plaintext the browser keeps

| Place | What happens | What to do |
| --- | --- | --- |
| HTTP cache (disk) | `no-store` tells the browser not to write the response to disk. [RFC 9111](https://www.rfc-editor.org/rfc/rfc9111#section-5.2.2.5) adds that this is "not a reliable or sufficient mechanism for ensuring privacy". | Send `no-store` on everything |
| Back/forward cache (memory) | Depends on the browser, see below | Clear the page when it is hidden or locked, and check the session again when it returns |
| History | Saves each URL and page title. Extensions with the history permission [can read both](https://developer.chrome.com/docs/extensions/reference/api/history). | Use one fixed title. Keep search text, tags and entry titles out of URLs. |
| Session restore (disk) | Can save form text, `sessionStorage` and session cookies, see below | Set `autocomplete="off"` on every field that holds Journal text |
| `localStorage`, IndexedDB, service worker caches | Written to disk if used | Do not put Journal content there |
| Spell checking | [Text may be sent to a third party](https://developer.mozilla.org/en-US/docs/Web/HTML/Reference/Global_attributes/spellcheck), depending on browser settings | Set `spellcheck="false"`, or make it the user's choice |
| Downloads | An Export or saved attachment is a normal file | Warn the user |

**Back/forward cache.** The three browsers treat `no-store` pages differently:

- Firefox [marks them](https://github.com/mozilla-firefox/firefox/blob/d3afe0fae96bc8cba019db843c74cc3178fdeb05/docshell/base/nsDocShell.cpp#L11717-L11727) and then [does not keep them](https://github.com/mozilla-firefox/firefox/blob/d3afe0fae96bc8cba019db843c74cc3178fdeb05/docshell/shistory/nsSHistory.cpp#L1603-L1604).
- Chrome [may keep them](https://developer.chrome.com/docs/web-platform/bfcache-ccns), for [three minutes by default](https://github.com/chromium/chromium/blob/9634207bf3029a99bfbd7b590bdbb114bbbddc05/content/browser/back_forward_cache/back_forward_cache_impl.cc#L468-L471). It drops them if a script on the page received a `no-store` reply, which ours would.
- Safari keeps `no-store` pages out [only when they use HTTPS](https://github.com/WebKit/WebKit/blob/10475defd5fd6d7b7fe17a7279cd3245f7a8e8c5/Source/WebCore/history/BackForwardCache.cpp#L157-L161). Ours would not, so the page must clear itself.

**Session restore.** Firefox saves text, posted data and cookies [for every site by default](https://github.com/mozilla-firefox/firefox/blob/d3afe0fae96bc8cba019db843c74cc3178fdeb05/browser/app/profile/firefox.js#L1659-L1661), and its option to encrypt that file is [off](https://github.com/mozilla-firefox/firefox/blob/d3afe0fae96bc8cba019db843c74cc3178fdeb05/browser/app/profile/firefox.js#L1618-L1619). Both [Firefox](https://github.com/mozilla-firefox/firefox/blob/d3afe0fae96bc8cba019db843c74cc3178fdeb05/toolkit/components/sessionstore/SessionStoreUtils.cpp#L519-L524) and [Chromium](https://github.com/chromium/chromium/blob/9634207bf3029a99bfbd7b590bdbb114bbbddc05/third_party/blink/renderer/core/html/forms/html_form_control_element_with_state.cc#L366-L379) skip fields marked `autocomplete="off"`. From the same code, an editor built on `contenteditable` does not appear to be saved. **Unverified:** what Safari saves.

The session secret in `sessionStorage` may also reach the disk. That is acceptable only because the server forgets it on lock and quit.

## HTTPS on localhost

Not worth it for v1.

- **What it would add:** proof that the page comes from Deer Dairy and not from another program on the same port. That works only if the browser trusts our certificate.
- **A public certificate is not possible.** The private key would ship inside the app. [Let's Encrypt](https://letsencrypt.org/docs/certificates-for-localhost/) says not to do this and that such certificates get revoked.
- **Our own certificate authority is dangerous.** Its key could be used to impersonate any website to that user. The [mkcert](https://github.com/FiloSottile/mkcert) README says it should not be used on end users' machines.
- **A self-signed certificate** shows a warning and teaches the user to click past it.
- **We lose little without it.** `http://127.0.0.1` already counts as trustworthy, so features that need a secure page, such as the microphone, still work. `Secure` cookies now work on loopback in Safari too, [since Safari 27](https://developer.apple.com/documentation/safari-release-notes/safari-27-release-notes).

[RFC 8252](https://www.rfc-editor.org/rfc/rfc8252#section-8.3), the standard for desktop apps that use a local server to sign in, also accepts plain HTTP on loopback because the request never leaves the device.

## Address and port

Use `127.0.0.1` in the URL, not `localhost`. RFC 8252 recommends the same. Chromium tries [`::1` before `127.0.0.1`](https://github.com/chromium/chromium/blob/9634207bf3029a99bfbd7b590bdbb114bbbddc05/net/dns/host_resolver_manager.cc#L369-L379) for `localhost`, so another program listening on `[::1]` at our port would get the user's page instead.

| | Fixed port | Random each launch | Random once, then remembered |
| --- | --- | --- | --- |
| Another program can take it before launch | Easily | No | Yes, once it has seen the port |
| A website can guess it | Yes | Must scan | Must scan |
| Bookmarks work | Yes | No | Yes |
| Microphone permission is remembered | Yes | No | Yes |

The last row matters because browser permissions belong to an [origin, which includes the port](https://w3c.github.io/permissions/#dfn-default-permission-key-comparison-algorithm). If voice to text records in the browser, a new port at each launch means a new permission prompt each time.

A random port is not a secret, since every program on the computer can see it. I recommend a random port at each launch, and moving to a remembered one only if voice to text needs it. In both cases, if the port is taken, pick another. Never assume that whatever is already listening there is Deer Dairy.

## How other apps do it

| | Jupyter Server | Syncthing | pgAdmin 4 desktop | Transmission |
| --- | --- | --- | --- | --- |
| Port | 8888, then others nearby | 8384, or a free one found at setup | Random, fixed optional | 9091 |
| First load | Long-lived token, passed through a private file | One-time token, valid for 10 seconds | Long-lived key in the URL | Optional password |
| Session | Signed cookie | Cookie, plus a CSRF token in a header | Cookie holding the same key | Session ID in a header |
| `Host` check | Yes | Yes | [Off by default](https://github.com/pgadmin-org/pgadmin4/blob/74a4471828a4b7181179c56de03e1310ead9266d/web/config.py#L207-L213) | Yes, unless a password is set |
| HTTPS | Optional | Optional, off by default | No | Not found in the code read |

**Jupyter Server** ([`db93ba3`](https://github.com/jupyter-server/jupyter_server/tree/db93ba3c9272b81655b5a70b42e29035a68d5fc6))

- It [refuses a non-local `Host`](https://github.com/jupyter-server/jupyter_server/blob/db93ba3c9272b81655b5a70b42e29035a68d5fc6/jupyter_server/base/handlers.py#L556-L596) when listening on loopback, and [checks `Origin`](https://github.com/jupyter-server/jupyter_server/blob/db93ba3c9272b81655b5a70b42e29035a68d5fc6/jupyter_server/base/handlers.py#L437-L482) and `Referer`.
- It [opens the browser with a file](https://github.com/jupyter-server/jupyter_server/blob/db93ba3c9272b81655b5a70b42e29035a68d5fc6/jupyter_server/templates/browser-open.html) to keep the token out of the arguments. This matters more for Jupyter than for us: its token is long-lived and is [enough to run code](https://github.com/jupyter-server/jupyter_server/blob/db93ba3c9272b81655b5a70b42e29035a68d5fc6/docs/source/operators/security.rst).

**Syncthing** ([`3875bc4`](https://github.com/syncthing/syncthing/tree/3875bc41607eb4843d7d95deb607ac5fe5d6efde))

- It [refuses a non-local `Host`](https://github.com/syncthing/syncthing/blob/3875bc41607eb4843d7d95deb607ac5fe5d6efde/lib/api/api.go#L624-L634) and needs a [CSRF token in a header](https://github.com/syncthing/syncthing/blob/3875bc41607eb4843d7d95deb607ac5fe5d6efde/lib/api/api_csrf.go#L48-L95) for its API.
- There is no password by default. Its [documentation](https://docs.syncthing.net/users/guilisten.html) calls listening on `127.0.0.1` "a reasonably safe default" because only someone logged in to the computer can reach it.
- Version 2.2.0 (December 2026) added a [one-time login token](https://github.com/syncthing/syncthing/pull/10810). It is [passed in the URL](https://github.com/syncthing/syncthing/blob/3875bc41607eb4843d7d95deb607ac5fe5d6efde/cmd/syncthing/main.go#L981-L998), [used up on first use](https://github.com/syncthing/syncthing/blob/3875bc41607eb4843d7d95deb607ac5fe5d6efde/lib/api/api_auth.go#L231-L247) and then removed by a redirect. The author hopes to make token login the default. This is the closest match to what I recommend.

**pgAdmin 4 desktop** ([`74a4471`](https://github.com/pgadmin-org/pgadmin4/tree/74a4471828a4b7181179c56de03e1310ead9266d))

- Its launcher [creates a random key](https://github.com/pgadmin-org/pgadmin4/blob/74a4471828a4b7181179c56de03e1310ead9266d/runtime/src/js/pgadmin.js#L241-L252), and the server [refuses requests without it](https://github.com/pgadmin-org/pgadmin4/blob/74a4471828a4b7181179c56de03e1310ead9266d/web/pgadmin/__init__.py#L1036-L1042). It opens in its own window, so the key does not pass through a browser launch command.
- The same key stays valid for the whole run, and is [written to the log](https://github.com/pgadmin-org/pgadmin4/blob/74a4471828a4b7181179c56de03e1310ead9266d/web/pgAdmin4.py#L146) at debug level.

**Transmission** ([`4c99ee7`](https://github.com/transmission/transmission/tree/4c99ee734cd91797f003b66efc371c7e5915ece2))

- It [checks `Host` against a list](https://github.com/transmission/transmission/blob/4c99ee734cd91797f003b66efc371c7e5915ece2/libtransmission/rpc-server.cc#L441-L481), added after the vulnerability below.

### Published vulnerabilities and what they teach

| Vulnerability | What went wrong | Rule for Deer Dairy |
| --- | --- | --- |
| [Transmission, CVE-2018-5702](https://github.com/transmission/transmission/pull/468) | A secret header stopped ordinary websites, but DNS rebinding let them read it from the server's own reply | Check `Host`. Never hand a secret to a caller that has not proved itself. |
| [Ollama, CVE-2024-28224](https://github.com/advisories/GHSA-5jx5-hqx5-2vrj) | The same attack, six years later | Check `Host` from the first version |
| [Vite, CVE-2025-24010](https://github.com/vitejs/vite/security/advisories/GHSA-vg6x-rcgg-rjx6) | Open CORS, and no `Origin` or `Host` check | Send no CORS headers |
| [webpack-dev-server, CVE-2026-14620](https://github.com/webpack/webpack-dev-server/security/advisories/GHSA-f5vj-f2hx-8m93) | `GET` requests changed things | A `GET` must never change anything |
| [Jupyter, CVE-2023-40170](https://github.com/jupyter-server/jupyter_server/security/advisories/GHSA-64x5-55rw-9974) | Other sites could include files, after an earlier fix missed one route | Put the checks around the whole server, not on each route |
| Jupyter, [CVE-2022-24757](https://github.com/jupyter-server/jupyter_server/security/advisories/GHSA-p737-p57g-4cpr) and [CVE-2026-86049](https://github.com/jupyter-server/jupyter_server/security/advisories/GHSA-c3mw-737p-c7g2) | Cookies, and later tokens from `Referer`, were written to logs | Never log request headers or query strings |
| [Jupyter, CVE-2026-40934](https://github.com/jupyter-server/jupyter_server/security/advisories/GHSA-5mrq-x3x5-8v8f) | Old cookies still worked after a password change and restart | Keep sessions in memory only. End them all when the Passphrase changes. |
| [Syncthing, CVE-2022-46165](https://github.com/syncthing/syncthing/security/advisories/GHSA-9rp6-23gf-4c3h) | A file name containing HTML ran as script | Treat file names and tags as text, with CSP behind that |

## Open questions

1. **Second launch.** If the user double-clicks the app while it is running, the new process must ask the running one for a fresh launch token. It needs a private way to do that, such as a file or socket only the user can open.
2. **Opening without the app.** Should a bookmark or restored tab show a Passphrase box, or only "Open Deer Dairy from its icon"? The second is safer.
3. **Reloads and new tabs.** With `sessionStorage`, a reload stays unlocked, but a new tab does not. Is that acceptable?
4. **Microphone.** Will voice to text record in the browser? If so, the port choice affects how often the user is asked for permission.
5. **Spell checking.** Off by default protects the text but removes a feature people expect while writing.
6. **Dates in URLs.** An address such as `/2026/12/24` leaves a record in browser history of which days were opened. Is that acceptable?
