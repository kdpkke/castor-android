package com.muratoreware.castorandroid.ui.main

import android.content.Context
import android.content.res.Configuration
import android.content.res.Resources
import castor.v1.DeviceOuterClass.Device
import castor.v1.DeviceOuterClass.DeviceType
import castor.v1.DeviceOuterClass.Fidelity
import castor.v1.DeviceOuterClass.Target
import com.muratoreware.castorandroid.theme.AppTheme
import java.net.URI
import java.util.Locale
import org.json.JSONObject

internal const val NATIVE_QUALITY = "native"
internal const val NATIVE_HEIGHT_CEILING = Int.MAX_VALUE
internal const val OPTIMIZED_QUALITY = "optimized"
internal const val OPTIMIZED_HEIGHT_CEILING = 1080

internal fun playbackQuality(saved: String): String =
  if (saved == NATIVE_QUALITY) NATIVE_QUALITY else OPTIMIZED_QUALITY

internal val receiverTypes =
  listOf(
    DeviceType.DEVICE_TYPE_DLNA,
    DeviceType.DEVICE_TYPE_CHROMECAST,
    DeviceType.DEVICE_TYPE_ROKU,
    DeviceType.DEVICE_TYPE_AIRPLAY,
    DeviceType.DEVICE_TYPE_FCAST,
  )

// Where the video cast last had got to. The video is known by a digest: its address is not written to the phone.
internal data class WatchedVideo(val digest: String, val positionMs: Long, val durationMs: Long) {
  // Where to take the video up, null to play it from its start: it had hardly begun, or was as good as over.
  fun resumeAt(video: String): Long? =
    positionMs.takeIf { digest == digest(video) && it >= HARDLY_BEGUN_MS && durationMs - it >= AS_GOOD_AS_OVER_MS }

  // Whether this is worth writing over what was written before: it is read every second.
  fun replaces(written: WatchedVideo?): Boolean =
    written == null || digest != written.digest || kotlin.math.abs(positionMs - written.positionMs) >= WRITTEN_EVERY_MS

  companion object {
    private const val HARDLY_BEGUN_MS = 10_000L
    private const val AS_GOOD_AS_OVER_MS = 60_000L
    private const val WRITTEN_EVERY_MS = 5_000L

    fun digest(video: String): String =
      java.security.MessageDigest.getInstance("SHA-256").digest(video.toByteArray()).joinToString("") { "%02x".format(it) }
  }
}

enum class VideoSourceMode {
  Automatic,
  WebPage,
  DirectStream;

  fun isPage(url: String): Boolean =
    when (this) {
      WebPage -> true
      DirectStream -> false
      Automatic -> {
        val extension = runCatching {
          URI(url).path.orEmpty().substringAfterLast('.').lowercase(Locale.ROOT)
        }
          .getOrDefault("")
        extension !in setOf("m3u8", "mpd", "mp4", "m4v", "webm", "mkv", "ts", "mov")
      }
    }
}

data class SavedTv(
  val name: String,
  val address: String,
  val type: DeviceType,
  val id: String = "",
  // Entered by hand: used at its exact address and never required to appear in a search.
  val manual: Boolean = false,
  // The identities of the TV whose code gave this FCast receiver. With them the receiver is found again where
  // that TV answers now; its address alone is never trusted after the choice.
  val pairedFor: Set<String> = emptySet(),
  // Chosen for now only: an FCast receiver scanned for a TV that has no identity to find it by again. Never saved.
  val once: Boolean = false,
) {
  constructor(
    device: Device
  ) : this(device.name.ifBlank { device.address }, device.address, device.type, device.id)

  // A saved address is a hint, not proof that the receiver is still there. Prefer its stable
  // discovery identity; never substitute another receiver that happens to reuse its address.
  fun available(devices: List<Device>): SavedTv? =
    devices
      .firstOrNull { it.type == type && it.address.isNotBlank() && matches(it) }
      ?.let(::SavedTv)

  private fun matches(device: Device): Boolean =
    when {
      id.isNotBlank() -> device.id == id
      device.address == address -> true
      manual -> false
      // Receivers saved before discovery identities kept only an address whose port changes when
      // the TV restarts. The same name and protocol on the same host is that receiver.
      else ->
        device.name == name &&
          receiverHost(address)?.let { it == receiverHost(device.address) } == true
    }

  fun target(): Target =
    Target.newBuilder()
      .apply {
        if (id.isNotBlank()) deviceId = id
        else setPinned(Target.Pinned.newBuilder().setAddress(address).setType(type))
      }
      .build()
}

enum class AppLanguage(val tag: String, val nativeName: String) {
  English("en", "English"),
  Italian("it", "Italiano");

  companion object {
    // Until the user chooses, Castor speaks Italian on a phone set to Italian and English everywhere else.
    fun forLocale(locale: Locale): AppLanguage = if (locale.language == Italian.tag) Italian else English

    // The phone's own language, whatever an app's screen was set to.
    fun system(): AppLanguage = forLocale(Resources.getSystem().configuration.locales[0])
  }
}

// Only app preferences persist here; video URLs are not written to these preferences.
class CastOptions(private val context: Context) {
  private val preferences = context.getSharedPreferences("casting-options", Context.MODE_PRIVATE)

  fun language(): AppLanguage =
    AppLanguage.entries.firstOrNull { it.tag == preferences.getString("language", null) }
      ?: AppLanguage.system()

  fun language(value: AppLanguage) {
    preferences.edit().putString("language", value.tag).apply()
  }

  fun theme(): AppTheme =
    AppTheme.entries.firstOrNull { it.preference == preferences.getString("theme", null) }
      ?: AppTheme.Dark

  fun theme(value: AppTheme) {
    preferences.edit().putString("theme", value.preference).apply()
  }

  // Debug mode: Castor writes what it logs to a file the user can send.
  fun debugMode(): Boolean = preferences.getBoolean("debug-mode", false)

  fun debugMode(on: Boolean) {
    preferences.edit().putBoolean("debug-mode", on).apply()
  }

  // The debug log to send, as other apps read it and where the user finds it: the last one that recorded a cast, a
  // search for TVs or a crash. Remembered at once as Castor dies of a crash.
  fun debugLogToSend(): Pair<String, String>? {
    val uri = preferences.getString("debug-log-uri", null) ?: return null
    return uri to (preferences.getString("debug-log-location", null) ?: return null)
  }

  fun debugLogToSend(uri: String, location: String, now: Boolean) {
    val edit = preferences.edit().putString("debug-log-uri", uri).putString("debug-log-location", location)
    if (now) edit.commit() else edit.apply()
  }

  fun localizedContext(): Context =
    context.createConfigurationContext(
      Configuration(context.resources.configuration).apply {
        setLocale(Locale.forLanguageTag(language().tag))
      }
    )

  fun television(): SavedTv? {
    val address = preferences.getString("tv-address", "").orEmpty()
    if (address.isBlank()) return null
    val type =
      DeviceType.forNumber(preferences.getInt("tv-type", DeviceType.DEVICE_TYPE_DLNA_VALUE))
    if (type !in receiverTypes) return null
    val id = preferences.getString("tv-id", "").orEmpty()
    return SavedTv(
      preferences.getString("tv-name", address).orEmpty(),
      address,
      type,
      id,
      // Before identities every receiver was saved without "tv-id"; since then, only addresses
      // entered by hand have none.
      preferences.getBoolean("tv-manual", preferences.contains("tv-id") && id.isBlank()),
      pairedFor = preferences.getStringSet("tv-paired-for", emptySet()).orEmpty().toSet(),
    )
  }

  fun television(tv: SavedTv) {
    // A TV chosen for now only is never written, so the next start does not find it.
    if (tv.once) return
    preferences
      .edit()
      .putString("tv-name", tv.name)
      .putString("tv-address", tv.address)
      .putString("tv-id", tv.id)
      .putBoolean("tv-manual", tv.manual)
      .putInt("tv-type", tv.type.number)
      .putStringSet("tv-paired-for", tv.pairedFor)
      .apply()
  }

  internal fun watched(): WatchedVideo? {
    val digest = preferences.getString("watched-video", null) ?: return null
    return WatchedVideo(digest, preferences.getLong("watched-position", 0), preferences.getLong("watched-duration", 0))
  }

  internal fun watched(video: WatchedVideo) {
    preferences
      .edit()
      .putString("watched-video", video.digest)
      .putLong("watched-position", video.positionMs)
      .putLong("watched-duration", video.durationMs)
      .apply()
  }

  // An address the user asked Castor to search directly, beside the saved TV's own.
  fun searchedHost(): String? = preferences.getString("searched-host", "").orEmpty().ifBlank { null }

  fun searchedHost(host: String) {
    preferences.edit().putString("searched-host", host).apply()
  }

  // What a Native cast keeps on each protocol of a TV, by verdictKey, as an engine last judged it. The engine runs
  // only for casts, so the TV picker shows what was learned then.
  internal fun verdicts(): Map<String, Fidelity> {
    val saved =
      runCatching { JSONObject(preferences.getString("verdicts", null) ?: return emptyMap()) }.getOrNull()
        ?: return emptyMap()
    return saved
      .keys()
      .asSequence()
      .mapNotNull { key ->
        Fidelity.values()
          .firstOrNull {
            it != Fidelity.UNRECOGNIZED &&
              it != Fidelity.FIDELITY_UNSPECIFIED &&
              it.name == saved.optString(key)
          }
          ?.let { key to it }
      }
      .toMap()
  }

  internal fun verdicts(learned: Map<String, Fidelity>) {
    val all = verdicts() + learned
    preferences.edit().putString("verdicts", JSONObject(all.mapValues { it.value.name }).toString()).apply()
  }

  // The FCast receivers paired by their codes, each for the one TV it was scanned on.
  internal fun fcastPairings(): List<FCastPairing> =
    decodePairings(preferences.getString("fcast-pairings", null))

  internal fun pairFCast(pairing: FCastPairing) {
    // A TV without identity is never remembered on disk; it is only used where it was scanned, for now.
    if (pairing.identities.isEmpty()) return
    preferences
      .edit()
      .putString("fcast-pairings", encodePairings(withPairing(fcastPairings(), pairing)))
      .apply()
  }

  internal fun forgetFCast(pairing: FCastPairing) {
    preferences.edit()
      .putString("fcast-pairings", encodePairings(fcastPairings() - pairing))
      .apply()
  }

  // Existing numeric ceilings belong to Optimized; Native now forbids any re-encoding.
  fun height(): String = playbackQuality(preferences.getString("height", NATIVE_QUALITY).orEmpty())

  fun subtitles(): String = preferences.getString("subtitles", "off").orEmpty()

  fun preferDirectDlna(): Boolean = preferences.getBoolean("prefer-direct-dlna", false)

  fun playback(height: String, subtitles: String, preferDirectDlna: Boolean) {
    preferences.edit()
      .putString("height", height)
      .putString("subtitles", subtitles)
      .putBoolean("prefer-direct-dlna", preferDirectDlna)
      .apply()
  }
}
