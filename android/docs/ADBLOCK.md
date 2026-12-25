# Browser and ad blockers

The page player uses **Mozilla GeckoView**, with the real **uBlock Origin** and
**AdGuard AdBlocker** Firefox extensions enabled together. There is one page,
without general browser chrome, tab management or an extension-disable control.
The Android System WebView and the earlier AdAway host-only blocker are no
longer used. This change stays in the Android layer; Castor's Go core is unchanged.

## Startup and lifetime

Gecko starts on the first webpage resolution, rather than for direct-stream
casting. One runtime belongs to the app process; each resolver owns a session.
Closing a page or stopping Castor closes its session, preserving extension
settings, downloaded filters and the app's existing preferences. Gecko uses an
app-private profile. Existing WebView cookies are not migrated or deleted.

Both signed XPI packages ship inside the APK. Installation verifies their pinned
SHA-256 hashes. GeckoView's AAR sets `xpinstall.signatures.required` to false, so
the hash pin, not Firefox's signature check, is the integrity control. An installed
extension is reused unless the APK pins a newer numeric version; then the pinned
package is verified and installed over it, keeping its storage. Both user/app
disable flags are cleared at startup.

Enabled is not filtering: an extension enables before its engine has loaded rules.
Before the first page of each app process, the engine loads a loopback page whose
script matches `/ads/custom_ads.js$script`, present in both bundled rule sets, until
that request is refused (60 seconds at most). No external host is contacted. This
proves that filtering is active; which blocker refused the request is not
observable without disabling the other, so independent filtering is verified by
the instrumentation tests. A failed startup is retried on the next page instead of
staying cached. Before each resolution the app also checks that both extensions are
enabled. A missing or disabled blocker, or filtering that never starts, fails the
request before opening the source page. The page panel shows protection as active
only after this check.

Gecko stops any script that runs for 20 seconds, counted by the clock. uBlock holds
page requests while it loads its filter lists, so on a phone too busy to finish in
time it is stopped at that point, never releases them, and no page opens until it
starts again. The engine therefore raises the limit to five minutes
(`dom.max_script_run_time`) before it installs or enables a blocker. Gecko has one
limit for the whole browser, so a page whose own script never ends is also stopped
later. Running the extensions in a process of their own (`extensionsProcessEnabled`)
avoids the limit too, but was not chosen: after that process was killed, AdGuard did
not always filter again until the app restarted.

uBlock updates its lists about 40 seconds after it starts, and a blocker that reloads
its lists occupies the thread every page request goes through. On a slow phone that
can take 20 seconds. The search for a page's streams lasts 30 seconds; the time in
which the browser did not answer is not counted, up to 20 seconds.

AdGuard awaits `tabs.create` for its internal first-install page before enabling
its default filters. A restricted `TabDelegate` serves only a trusted blocker's
own `moz-extension:` pages in temporary, undisplayed sessions. It refuses external
promotional pages, releases completed setup sessions, and cannot replace the
source player. Site-created new windows and top-level non-HTTP(S) navigation are
refused. Subframes can use HTTP(S), `about:blank` and `about:srcdoc`: inline widget
documents inherit the embedding page's origin and remain subject to the blockers.
This includes the inline documents required by Cloudflare Turnstile. The site
still decides whether its verification succeeds.
Embedded `about:blank` and `about:srcdoc` frames are allowed for inline widgets,
including Cloudflare Turnstile. Top-level navigation cannot open `about:srcdoc`;
file/content URLs remain refused. A site's challenge can still reject an embedded
browser; this compatibility setting does not guarantee challenge completion.

Filter lists update through the extensions' normal mechanisms. Extension code
updates with the app, which pins the package, checksum and version in
`BrowserEngine.blockers`. The application does not modify or repackage
either extension, does not ask AMO for updates and never installs an unpinned
download. Change the version in `castor-browser/manifest.json` with any change to
that extension: GeckoView reinstalls a built-in extension only when its version
changes.

## Stream capture and trust boundary

`castor-browser/` is a small, app-owned built-in extension. It observes successful
HTTP responses and the request headers needed to replay video. Requests cancelled
by either blocker never become responses or stream candidates. HLS/DASH and video
MIME types are supported alongside familiar URL suffixes. HTML video sources are
admitted only after that URL has produced a successful response. Merely placing a
blocked advertisement's URL in a video element cannot admit it.

Only the isolated top-level content script communicates with the session's
native port. Frame players report through the extension background script;
websites receive no JavaScript-to-native interface or window-message bridge.
Native code checks session/port ownership, URL schemes, credentials, message
sizes and candidate limits. Main-document HTTP errors from the background script
carry their tab id and reach only the session that owns that tab once its content
script has identified it. Response records are scoped to their top-level
navigation, and the app also discards responses to requests that started before
its own navigation: a late reset or a request still in flight from the previous
document cannot become a candidate for the next page. Page closure clears them. Replayed headers exclude the browser's
connection, range, compression and cache-validation state (`Accept-Encoding`,
`If-None-Match` and similar): another reader would otherwise receive compressed
bytes or a 304 without a body. HLS named by MIME type uses the same renewable
loopback playlist as a `.m3u8` URL. The extension starts and reports page videos
only while a resolution is extracting; on a retained page the user's own Play is
still captured, and paused videos stay paused. File/content URLs, TLS bypasses
and protected-media permissions remain unsupported.

If Gecko's content process crashes or is killed, the session is reopened on the
next resolution and the page panel reports the interruption.

The existing source RPC, replay headers, loopback HLS capabilities, renewal,
cancellation and receiver protocols remain in place. Failed interactive
extraction keeps the page for Play and retry without a reload. Background HLS
renewal stays noninteractive. HTTP errors in the main document remain visible;
failed subresources do not fail the page.
Main HTTP failures also have a validated background-extension notification path:
an empty error document cannot be required to execute a content script before
the resolver can handle its HTTP status. Gecko's TextureView backend participates
in Compose's scrolling and clipping; it avoids a separate SurfaceView layer at
the cost of some rendering performance while the page is visible.

## Pinned components and licenses

| Component | Version | Source / license |
| --- | --- | --- |
| GeckoView | 162.0.20261218144139 | [Mozilla Maven](https://maven.mozilla.org/maven2/org/mozilla/geckoview/geckoview/162.0.20261218144139/) · [Firefox source](https://firefox-source-docs.mozilla.org/contributing/contribution_quickref.html) · MPL 2.0 |
| uBlock Origin | 1.78.2 | [Signed AMO package](https://addons.mozilla.org/firefox/downloads/file/5456990/ublock_origin-1.78.2.xpi) · [corresponding source](https://github.com/gorhill/uBlock/tree/1.78.2) · GPL 3.0 |
| AdGuard AdBlocker | 5.6.4.15 | [Signed AMO package](https://addons.mozilla.org/firefox/downloads/file/5454476/adguard_adblocker-5.6.4.15.xpi) · [corresponding source](https://github.com/AdguardTeam/AdguardBrowserExtension/tree/v5.6.4) · GPL 3.0 (repository LICENSE; AMO lists LGPL-3.0-only) |

The XPI packages, their original notices and additional full license texts are
in `app/src/main/assets/extensions/`. The AdGuard XPI carries no license file of its
own. Both pinned hashes match the AMO file metadata for these versions. Source snapshots must accompany binary
redistribution as required by those licenses; the engine and extensions are
separate components and Castor's own source remains MIT licensed.
`extensions/NOTICE.txt` links the corresponding source archives, including
Gecko's exact native revision `240969af5975604545e2a230c17bcb3868808f45`.

- uBlock XPI SHA-256: `8e2ab7a53250b3543318fe5bf98c5017333296b5d24d6070add67142818d10fe`
- AdGuard XPI SHA-256: `eb983b76f34a9947cbb34db41cf2f41e98f2cd7b7ee0cff7e6f8da8a67b4354a`

## Updating the browser

The **Browser updates** workflow looks for a newer GeckoView, uBlock Origin and
AdGuard every Monday, one after the other in the same run; **Actions → Browser
updates → Run workflow** does it at once. One that fails does not hold back the
rest. `android/scripts/browser_update.py` asks Mozilla for
the newest version, checks the package against its published checksum, name and
version, and changes the pin, this page and `NOTICE.txt` together. A blocker waits
until its source has a tag, which its license needs.

Each update has its own branch and pull request and passes the whole Android
validation. Main then advances to exactly the tested commit, unless main moved
meanwhile: the next run tries again on the new one. If a test fails, the pull
request stays open and main is unchanged. Close it to leave that version out. An
extension that asks for more permissions, or moves to another manifest version, is
always left to a person.

No release is published: an update reaches phones with the next Castor release.
GitHub stops scheduled workflows after 60 days without activity in the repository;
the Actions page turns them on again. Dependabot is not used: it can raise
GeckoView's version, but not the blockers, which no package registry it reads has.

To make an update by hand, run
`python3 android/scripts/browser_update.py files ublock-origin` (or `adguard`, or
`geckoview`) in a clean checkout: it only edits the files.

## Verification and size

`BrowserAdBlockIntegrationTest` checks both installed/enabled extensions, proves
each can filter independently after initialization, and verifies that a disabled
blocker prevents page loading. Local fixtures use real generic rules present in
both packages: an ad script attempts to replace the page and video ads appear
before the legitimate stream. No external advertising server is contacted.
Browser fixtures cover rendering, real Play input, popup refusal, retry without
reload, HTTP errors, headers/cookies, HLS renewal, cancellation and simulated
DLNA playback.

GeckoView includes its own browser engine and increases APK size and memory
use. The interface is minimal; the binary is not as small as System WebView.
The default build supports ARM64 and x86-64. Use `-Pcastor.abi=arm64-v8a` for a
smaller phone-only APK or `-Pcastor.abi=x86_64` for an emulator-only APK. Quote
the complete `'-Pcastor.abi=arm64-v8a'` argument in PowerShell. This
selects packaged libraries; it does not rebuild Castor's native engine.

Two blockers can overlap or break a site's player. The startup check adds one
loopback page load per app process. No blocker guarantees removal of every
advertisement, and a page may still navigate itself to an unfiltered page.
Remaining media candidates still pass Castor's media inspection. This does not
make offline or DRM-protected video playable. Local fixtures alone do not prove
playback of a public webpage on a real television.
