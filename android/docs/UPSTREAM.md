# Upstream core integration

Upstream: https://github.com/stupside/castor. Android: https://github.com/kdpkke/castor-android.

## Ownership and baseline

`android/`, `cmd/castor-android`, the two Android workflow files and the root `README.md`, `ARCHITECTURE.md`, `CONTRIBUTING.md` and `SECURITY.md` belong to this community project. These documents describe Android and link to upstream for core documentation. Existing Go packages, generated contracts and the Whisper pin retain their upstream layout and history. The module remains `github.com/stupside/castor` so Go's internal-import rules work without copying or exposing private service implementations.

`android/upstream.json` records the integrated stable tag and its immutable commit. Its `integrationBase` is the upstream commit actually merged: the tag's commit, unless upstream main was merged ahead of a release, as stupside/castor#74 was before 2.2.0. The current integration advances from `47fcf56` to `c2c0328`, the v2.6.1 release. Android versions and release tags are independent of this baseline.

The core uses upstream's encoder families, recovery and device state machines. Android selects the superfast software preset on phones with MediaCodec and carries a DLNA stream on in software when its hardware encoder fails. Upstream's encoder pool retires the encoder that crashed or hung and leaves the other hardware encoders in use. Android Restart keeps the public cast ID and addresses each media attempt separately. The embedded API accepts Android's authenticated discovery bridge so the host can use NSD and SSDP. On Android 14 and later, discovery prefers an address on the receiver's local network when NSD resolves several.

Generated HLS subtitles carry their language. For a compatible original MKV, Native playback preserves the source audio and subtitle tracks, including when another audio track is marked default. The receiver can select among the tracks it supports. Android-specific protobuf fields use numbers from 1000.

For a Native cast of a seekable phone video, Android leaves delivery to the engine. The media server can forward a compatible file from its loopback listener to a self-fetching receiver as well as a DLNA renderer. The TV receives a LAN media URL that supports byte ranges. On Chromecast a playing MP4 source must advance after a seek. If the receiver stays buffered at the new position, the driver pauses and resumes the same media session once.

AirPlay video v2 seeks within the original finite MP4 by addressing the queued item. The receiver confirms its position in a fresh playback report. A seek during pause keeps the item paused.

## Android extensions in the core

Upstream's files and tests are taken as they are. What only Android does lives in files of its own where possible, reached through a small hook. Each place is marked `Android extension` in the source. A hook that is not set leaves upstream's behaviour.

Engine (`services/mediaserver/internal/cast/`):

- `execute/original.go`, `media/native_source.go`, `compose` and `output/forward`: the Native quality. The source's own file or tracks reach the receiver unconverted, a receiver can seek in the original, and DLNA renderers get an MP4 with its index first.
- `execute/embedded.go`: text subtitles inside an MKV, kept in the original or carried into a new Matroska stream.
- `execute/move.go` and `recovery/move.go`: a seek or a pause on a sound-only speaker, made from what the read already holds.
- `execute/carryon.go` and `splice/before.go`: a failed hardware encoder carried on in software within the same stream.
- `execute/production/demux.go`: an ffmpeg that says its input failed is not blamed on the hardware encoder.
- `execute/inspection/resolution.go`: a file measured while its link was resolved is not measured again.
- `output/finite.go`: a playlist that keeps every fragment of a program with an end.
- `lend/device.go`: the position is read each second instead of every five, and a receiver without a pause is stopped and resumed.
- `recovery/cast.go`: seeks made within one second of each other move the cast once. Upstream waits 400 ms.

Devices (`services/apiserver/internal/device/`):

- `airplay` and `fcast`, with pairing.
- `dlna/held.go`: up to 45 seconds for a renderer that holds Play behind a message on its screen.
- `dlna/didl.go` and `execute/original.go`: a source's own file is served with the type and the `contentFeatures.dlna.org` its DIDL metadata states (`ProgressiveSupport.source_headers`), and a Samsung that asks is told its length.
- `dlna/protocolinfo.go` and `output/progressive/serve.go`: a stream made for a Samsung that can be sought in time answers with the features its metadata states (`ProgressiveSupport.time_seek_headers`) and with its length.
- `execute/adjust.go`: such a renderer asking for a position the stream it has already begins at is served it again, without another read of the source.
- `output/progressive/timeseek.go`: such a renderer is told which positions it may ask for, also when it asks before it plays.
- `lend/device.go` and `cast/run.go`: such a renderer makes the viewer's seek itself, and is stopped before its stream is cut where it does not. Any other renderer is moved as before.
- `execute/adjust.go` and `output/progressive`: a position such a renderer asks for is served from what the read already holds of it, where 20 s or more lie past it. A Samsung asks each time its viewer resumes.
- `health/tracker.go`: a renderer that asked for the stream again is held for want of media only once 5 s have passed. Upstream waits for one reading.
- `dlna/session.go`: a receiver that refuses Pause with 701 twice while it plays on is held as one without a pause.
- `dlna/protocolinfo.go`: sound-only renderers, and the renderer's own format list in the debug log.
- `chromecast/playback.go`: the commands the receiver says it supports.

The v2.6.1 integration replaced these Android copies with upstream's implementation: the Chromecast TLS fallback, DLNA recovery after error 701, Samsung subtitle announcements, extended HLS segment formats, audio joins between MPEG-TS encoders and the retirement of failed encoders. The connection log no longer has a line for each Chromecast TLS attempt or each DLNA handover step.

## Starting a core update

Start an integration when you are ready to take the next upstream release. Open **Actions → Upstream releases → Run workflow** on `main`. Each manual run selects the lowest published stable version above the recorded tag. It ignores drafts, prereleases and non-version tags, and recognizes the historical `castor-vX.Y.Z` and `castor-X.Y.Z` tags. To integrate another waiting release, start the workflow again.

1. Verify that the recorded upstream tag has not moved.
2. Fetch the selected upstream tag and resolve it to a commit; create or reuse `upstream-release/<tag>` and merge main and that release, preserving history.
3. Ordinary content conflicts confined to the four Android-owned root documents keep the Android version. This rule applies only when merging the upstream release, never when merging Android main into an existing update branch. Code conflicts, other documents, renames, deletions, additions and file-mode changes still stop integration and open one issue identifying the release and paths. Main remains unchanged. The runner's incomplete merge is disposable.
4. Record the release SHA in `android/upstream.json`, push the update branch without force and open/reuse its PR.
5. Call the reusable Android validation workflow explicitly. A PR/push created with `GITHUB_TOKEN` does not reliably start unattended downstream CI; no personal access token is needed for this design.
6. Require synchronization tests, Go tests/vet/race checks, both Android native ABI builds, 10+ JVM tests, lint and the complete 28+ device-test suite on Android 17 with 16 KB pages. Tests run with read-only repository permissions and no signing secrets.
7. Reject automatic integration of `.github/`, updater or device-validation script changes. Otherwise, recheck the PR/head and original main SHA, then fast-forward main only to the exact tested commit. A concurrent main/branch change stops integration. No reset, rebase, force-push or deletion is used.

Checks failing leave the PR open. Conflicts outside the documentation rule produce an issue. A manually closed update PR pauses that release until reopened. The workflow does not close user issues or send messages to the upstream maintainer. Source integration does not publish an Android release.

Android compilation depends on `:client:bufGenerate`: each changed contract regenerates the official Connect-Kotlin client from the same checkout used to build the engine. Java message generation uses those same Protobuf sources. Generated clients are build outputs rather than merged snapshots. Generation updates the communication code; new UI controls or incompatible contract changes still require Android development and tests. The current core source/history integration remains in place; adopting Buf alone does not extract the Android Go host into a separate dependency.

The WebView bridge emits Castor's canonical HLS identity, `application/x-mpegURL`, in `Stream.content_type`. HTTP response MIME headers can still use `application/vnd.apple.mpegurl`.

The two core fixes the 2.0.0 integration carried, proposed in stupside/castor#71 (HLS MIME aliases and a recognized MIME type kept authoritative; errors a Stop provokes no longer reported as `FAILED: cast stopped` or `file already closed`), are upstream since stupside/castor#74. That integration took upstream's implementation of every file the two fixes had touched and removed Android's own copies, including `output/interrupted.go`, which upstream's `teardown` package replaces. Their regression tests are upstream's.

Authentication uses the repository's short-lived GITHUB_TOKEN, scoped separately for preparation, read-only testing and final publication. Repository Actions settings must allow workflow-created PRs. A repository policy disallowing direct main updates will stop the final push; do not silently bypass such a policy.

## Manual repair

Resolve the reported conflicts on the update branch and preserve both Android adapters/security and upstream ownership. Run the build/test commands in [the Android guide](../README.md), including regenerated protobuf Java and rebuilt Go binaries when contracts change. Reopen a deliberately closed update PR if automatic integration should resume, then rerun Upstream releases. Workflow changes require human review and a manual merge after validation. Record the new tag/SHA only with the actual integration.

To undo an incompatible integration, prepare and review a new revert commit, rebuild and test. Keep history and previously published Android binaries; do not reset or force-push main. The original fork and PR #68 remain available as provenance.

## Android distributions

Only maintainer-published releases use the release signing identity recorded in their release notes. The updater does not read/upload the private key. CI debug APKs are temporary test artifacts with a different signer; they cannot update a release installation. Distribute GPL corresponding sources/notices alongside an APK. Android app versionCode/versionName are independent of the core tracking file and must advance for an actual Android update.

The upstream desktop release-please/container/Homebrew workflows are retained in source but disabled through repository Actions settings. Only Android validation, Upstream releases and [Browser updates](ADBLOCK.md#updating-the-browser) are enabled here. A future update changing workflow files is held for manual review before it can affect repository automation.
