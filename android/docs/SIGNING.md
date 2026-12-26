# Release signing

Stable APKs use a dedicated RSA 4096-bit release key, separate from local and CI
debug keys. The public [X.509 certificate](signing/release-cert.pem) identifies
the signer; its SHA-256 fingerprint is:

```text
8B:08:59:49:3C:CA:B4:35:65:A7:19:D2:E8:67:BE:81:5D:65:1C:49:60:3E:70:7F:1E:8E:82:30:9A:CD:9D:BB
```

The certificate expires on 2054-03-08. It contains no private key. Verify a
download with the Android SDK Build Tools:

```sh
apksigner verify --verbose --print-certs castor-android.apk
sha256sum --check SHA256SUMS.txt
```

Compare the signer fingerprint above and the file checksum published with the
release. The certificate fingerprint stays the same across updates; each APK has
its own checksum. This verifies the signing identity and file integrity, without
guaranteeing that Android or Play Protect will accept an installation silently.
A paid certificate is not required for APK distribution.

## Key change in 1.1.0

Android 1.0.0 was signed with a different release key (SHA-256
`9E:FA:FE:98:5C:04:D4:72:8B:9A:9D:93:A8:26:C9:E0:C3:2E:EA:EC:77:FD:35:87:C0:28:A4:83:EB:67:7C:85`).
That key is retired: it is no longer available to the maintainer. Starting with
1.1.0, releases use the key above. Android treats the change like a different
signer, so a 1.0.0 installation must be uninstalled before installing 1.1.0;
uninstalling removes its saved app preferences. Later updates install normally.

## Package change in 2.0.0

Starting with 2.0.0 the app's identity on Android and Google Play is
`com.muratoreware.castorandroid`; 1.x releases used `io.github.stupside.castor`.
Android treats them as two different apps: 2.0.0 installs beside 1.x and does not
update it or receive its saved preferences. Install 2.0.0, then uninstall the old
Castor. The release key is unchanged, and later releases update 2.0.0 normally.

## Moving from development builds

Current development builds use `com.muratoreware.castorandroid.debug` and appear as
**Castor (test)**. They install alongside the stable app and have separate preferences.
They do not update the stable installation or require its removal.

Android cannot update the same package with a different key. Legacy development
builds using `io.github.stupside.castor` must be uninstalled before installing a
stable release; uninstalling removes their saved preferences. Subsequent stable
updates preserve app data when signed with this release key and a higher `versionCode`.

## Maintainer procedure

Keep the encrypted PKCS12 keystore outside the repository, with access limited to
the maintainer account. Store an encrypted backup on a separate device and its
password separately in a password manager. Losing either prevents future updates
under the existing identity. Never generate a replacement key for each release.
No private key or password belongs in a commit, source archive or release asset.
Upstream synchronization and validation CI do not receive signing credentials.

Commit everything the release contains, build the native runtime from that commit using the
[build guide](../README.md#build-on-windows), then run
`:app:assembleRelease :app:lintRelease` from `android/`. The release variant is
unsigned so contributors can build without access to the maintainer's key. Packaging a
release stops when the engine was built from other sources than those committed.

For example, in PowerShell 7 from `android/`, with an existing keystore and
password file in the maintainer's protected signing directory:

```powershell
$tools = Join-Path $env:ANDROID_HOME 'build-tools/37.0.0'
$signing = Join-Path $env:USERPROFILE '.android/castor-android-signing'
$release = 'app/build/outputs/apk/release'
& "$tools/zipalign.exe" -f -P 16 4 "$release/app-release-unsigned.apk" "$release/app-release-aligned.apk"
if ($LASTEXITCODE -ne 0) { throw 'APK alignment failed' }
& "$tools/apksigner.bat" sign --ks "$signing/castor-android-release.p12" --ks-key-alias castor-android-release --ks-pass "file:$signing/release-password.txt" --v4-signing-enabled false --out "$release/castor-android.apk" "$release/app-release-aligned.apk"
if ($LASTEXITCODE -ne 0) { throw 'APK signing failed' }
& "$tools/apksigner.bat" verify --verbose --print-certs "$release/castor-android.apk"
if ($LASTEXITCODE -ne 0) { throw 'APK signature verification failed' }
& "$tools/zipalign.exe" -c -P 16 4 "$release/castor-android.apk"
if ($LASTEXITCODE -ne 0) { throw 'Signed APK alignment check failed' }
Get-FileHash "$release/castor-android.apk" -Algorithm SHA256
```

Set `JAVA_HOME` and `ANDROID_HOME` as in the build guide. The password file is a
local convenience protected by filesystem permissions; it is not an encrypted
password backup. Align before signing and never modify the signed APK. These
commands replace the previous generated release outputs.

Publish the verified APK with its checksum, signer fingerprint, project source
snapshot and the corresponding native-source archive required by FFmpeg's GPL
components. Tag Android releases independently, for example `android-v1.0.0`.

## Google Play bundle

Google Play takes an Android App Bundle, not an APK, and does not allow the GitHub
updater. The `play` build type is the release build without it:
`app/src/play/AndroidManifest.xml` removes `REQUEST_INSTALL_PACKAGES` and the
updater's two receivers, and a build without that permission never offers a GitHub
release. The bundle carries both ABIs; Play gives each device only its own.

Sign the bundle with `jarsigner`, from `android/` after the native build:

```powershell
.\gradlew.bat ':app:bundlePlay'
$signing = Join-Path $env:USERPROFILE '.android/castor-android-signing'
$bundle = 'app/build/outputs/bundle/play'
& "$env:JAVA_HOME/bin/jarsigner.exe" -keystore "$signing/castor-android-release.p12" -storetype PKCS12 -storepass:file "$signing/release-password.txt" -sigalg SHA256withRSA -digestalg SHA-256 -signedjar "$bundle/castor-android-play.aab" "$bundle/app-play.aab" castor-android-release
if ($LASTEXITCODE -ne 0) { throw 'Bundle signing failed' }
& "$env:JAVA_HOME/bin/jarsigner.exe" -verify "$bundle/castor-android-play.aab"
if ($LASTEXITCODE -ne 0) { throw 'Bundle signature verification failed' }
```

`jarsigner -verify -strict` fails on any self-signed certificate, which Android
keys are; plain `-verify` checks the signature. The key that signs the first
upload is the bundle's upload key. Play App Signing then signs what Play delivers
with its own key, unless the Play Console is told before the first open-testing or
production release to use a copy of the release key. With Play's key, installations
from Play and from GitHub have different signers and cannot update each other.
