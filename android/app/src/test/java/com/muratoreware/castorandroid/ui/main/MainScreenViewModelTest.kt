package com.muratoreware.castorandroid.ui.main

import castor.v1.DeviceOuterClass.Device
import castor.v1.DeviceOuterClass.DeviceType
import castor.v1.DeviceOuterClass.Target
import org.junit.Assert.*
import org.junit.Test

class MainScreenViewModelTest {
  private val target = Target.newBuilder().setDeviceId("living-room").build()

  @Test
  fun aDirectLinkIsLeftToTheEngineOnDlnaAndFCastAndServedElsewhere() {
    fun tv(type: DeviceType) = Device.newBuilder().setId("tv").setType(type).build()
    assertFalse(MainScreenViewModel.servesDirectLink(tv(DeviceType.DEVICE_TYPE_DLNA)))
    assertFalse(MainScreenViewModel.servesDirectLink(tv(DeviceType.DEVICE_TYPE_FCAST)))
    val fetching =
      listOf(
        DeviceType.DEVICE_TYPE_CHROMECAST,
        DeviceType.DEVICE_TYPE_AIRPLAY,
        DeviceType.DEVICE_TYPE_ROKU,
      )
    for (type in fetching) assertTrue(type.name, MainScreenViewModel.servesDirectLink(tv(type)))
    // A TV whose kind the screen does not know yet is still served.
    assertTrue(MainScreenViewModel.servesDirectLink(Device.newBuilder().setId("tv").build()))
  }

  @Test
  fun savedReceiverRequiresCurrentEvidenceAndRefreshesItsAddressByIdentity() {
    val device =
      Device.newBuilder()
        .setId("dlna:living-room")
        .setName("Living room")
        .setType(DeviceType.DEVICE_TYPE_DLNA)
        .setAddress("http://192.0.2.10:1938/")
        .build()
    val saved = SavedTv(device).copy(address = "http://192.0.2.10:1487/")
    assertNull(saved.available(emptyList()))
    assertEquals(SavedTv(device), saved.available(listOf(device)))
    assertNull(
      saved.available(
        listOf(device.toBuilder().setId("dlna:another-tv").setAddress(saved.address).build())
      )
    )
    assertNull(
      saved.available(listOf(device.toBuilder().setType(DeviceType.DEVICE_TYPE_ROKU).build()))
    )
  }

  private fun heardAt(positionMs: Long?, paused: Boolean = false) =
    com.muratoreware.castorandroid.data.PlaybackObservation(positionMs, 3600_000, paused, canPause = true, canSeek = true)

  @Test
  fun theTimeShownMovesAtEachSecondHoweverTheDeviceIsHeard() {
    // The engine asks the TV about every second, the app asks the engine about every second, and the TV answers in whole
    // seconds: what is heard of a video playing on time jumps by two and three.
    var state = PlaybackUiState()
    var engineSaid = 0L
    val heard = mutableListOf<Long>()
    val shown = mutableListOf<Long>()
    for (now in 0L..60_000L step 10) {
      if (now % 1_370 == 0L) engineSaid = now / 1000 * 1000
      if (now % 1_050 == 0L) {
        state = state.heard(heardAt(engineSaid), now)
        heard += engineSaid / 1000
      }
      shown += state.position(now)!! / 1000
      assertTrue("At $now it shows ${state.position(now)}", now - state.position(now)!! in 0..1_000)
    }
    assertTrue("What is heard jumps", heard.zipWithNext().any { (a, b) -> b - a >= 2 })
    assertEquals("Every second is shown, in order and once", (0L..shown.last()).toList(), shown.distinct())
    assertEquals(shown.sorted(), shown)
  }

  @Test
  fun theTimeShownFollowsTheDeviceWhenItStopsSeeksOrPauses() {
    val playing = PlaybackUiState().heard(heardAt(100_000), 0)
    // A TV waiting for the video keeps saying the same: the clock does not run on without it.
    var stalled = playing
    for (now in 1_000L..30_000L step 1_000) stalled = stalled.heard(heardAt(100_000), now)
    assertEquals(105_000L, stalled.position(30_000))
    assertEquals("It starts again from where the TV is", 101_000L, stalled.heard(heardAt(101_000), 31_000).position(31_000))
    // The viewer's own seek, however short, is not taken for a late report.
    val back = playing.copy(seekTargetMs = 101_000).heard(heardAt(101_000), 3_000).copy(seekTargetMs = null)
    assertEquals(101_000L, back.position(3_000))
    assertEquals(102_000L, back.position(4_000))
    // Paused, the time stays where it was shown, and does not step back to a report that was late.
    val paused = playing.heard(heardAt(101_000, paused = true), 2_500)
    assertEquals(102_500L, paused.position(2_500))
    assertEquals(102_500L, paused.position(60_000))
    assertEquals(103_500L, paused.heard(heardAt(101_000), 60_000).position(61_000))
    // It never runs past the end, and says nothing where the device does not.
    assertEquals(3600_000L, PlaybackUiState().heard(heardAt(3599_000), 0).position(4_000))
    assertNull(playing.heard(heardAt(null), 1_000).position(1_000))
  }

  @Test
  fun onlyTheVideoCastLastIsTakenUpWhereItWasLeftAndNotAtEitherEnd() {
    val film = "https://example.org/film.mkv?token=secret"
    fun at(seconds: Long) = WatchedVideo(WatchedVideo.digest(film), seconds * 1000, 3600_000)
    assertEquals(1_800_000L, at(1800).resumeAt(film))
    assertNull(at(1800).resumeAt("https://example.org/another.mkv"))
    assertNull("It had hardly begun", at(9).resumeAt(film))
    assertNull("It was as good as over", at(3550).resumeAt(film))
    assertFalse("Its address is not kept", at(1800).toString().contains("example.org"))

    assertTrue(at(1800).replaces(null))
    assertFalse("Read every second, it is not written every second", at(1803).replaces(at(1800)))
    assertTrue(at(1805).replaces(at(1800)))
    assertTrue("Moved back, too", at(60).replaces(at(1800)))
    assertTrue(at(1800).replaces(at(1800).copy(digest = WatchedVideo.digest("another"))))
  }

  @Test
  fun legacyEntriesFollowTheirReceiverWhileManualOnesKeepTheirAddress() {
    val device =
      Device.newBuilder()
        .setId("dlna:living-room")
        .setName("Living room")
        .setType(DeviceType.DEVICE_TYPE_DLNA)
        .setAddress("http://192.0.2.10:1938/")
        .build()
    val moved = device.toBuilder().setAddress("http://192.0.2.10:1487/").build()
    // Saved before identities: the same name on the same host is the receiver after a restart.
    val legacy = SavedTv(device.name, device.address, device.type)
    assertEquals(SavedTv(device), legacy.available(listOf(device)))
    assertEquals(SavedTv(moved), legacy.available(listOf(moved)))
    assertNull(legacy.available(listOf(moved.toBuilder().setName("Bedroom").build())))
    assertNull(
      legacy.available(listOf(moved.toBuilder().setAddress("http://192.0.2.11:1487/").build()))
    )
    val manual = SavedTv("Typed address", device.address, device.type, manual = true)
    assertEquals(SavedTv(device), manual.available(listOf(device)))
    assertNull(manual.available(listOf(moved.toBuilder().setName("Typed address").build())))
  }

  @Test
  fun discoveredTvKeepsItsIdentityWhenItsDescriptionPortChanges() {
    val first =
      Device.newBuilder()
        .setId("dlna:uuid:living-room")
        .setName("Living room")
        .setType(DeviceType.DEVICE_TYPE_DLNA)
        .setAddress("http://192.0.2.10:1487/")
        .build()
    val moved = first.toBuilder().setAddress("http://192.0.2.10:1938/").build()
    for (device in listOf(first, moved)) {
      val request =
        MainScreenViewModel.request(
          "https://example.org/video.mp4",
          false,
          SavedTv(device).target(),
          "1080",
        )
      assertEquals(first.id, request.target.deviceId)
      assertFalse(request.target.hasPinned())
    }
  }

  @Test
  fun manuallyEnteredTvStillUsesItsExactAddress() {
    val address = "http://192.0.2.10:1487/custom/description.xml"
    val saved = SavedTv("Manual receiver", address, DeviceType.DEVICE_TYPE_DLNA)
    val request =
      MainScreenViewModel.request("https://example.org/video.mp4", false, saved.target(), "1080")
    assertEquals(address, request.target.pinned.address)
    assertEquals(DeviceType.DEVICE_TYPE_DLNA, request.target.pinned.type)
    assertFalse(request.target.hasDeviceId())
  }

  @Test
  fun automaticSourceDetectionIgnoresQueryStringsAndHonorsOverrides() {
    for (url in
      listOf(
        "https://example.org/live.M3U8?token=private",
        "https://example.org/movie.mp4",
        "https://example.org/live.mpd#player",
      )) {
      assertFalse(VideoSourceMode.Automatic.isPage(url))
      assertTrue(VideoSourceMode.WebPage.isPage(url))
    }
    for (url in
      listOf(
        "https://dlive.sx/watch.php?id=877",
        "https://example.org/watch?file=movie.mp4",
        "https://example.org/player",
      )) {
      assertTrue(VideoSourceMode.Automatic.isPage(url))
      assertFalse(VideoSourceMode.DirectStream.isPage(url))
    }
  }

  @Test
  fun pageAndDirectStreamHaveDifferentContractSources() {
    val page = MainScreenViewModel.request("https://example.org/watch", true, target, "720")
    val direct =
      MainScreenViewModel.request("https://example.org/video.m3u8", false, target, "2160")
    assertEquals(listOf("https://example.org/watch"), page.source.pages.urlsList)
    assertFalse(page.source.hasStream())
    assertEquals("https://example.org/video.m3u8", direct.source.stream.url)
    assertFalse(direct.source.hasPages())
    assertEquals(2160, direct.preferences.maxHeight)
    assertEquals(target, direct.target)
    assertTrue(direct.preferences.managedPlayback)
    assertTrue(page.preferences.managedPlayback)
  }

  @Test
  fun nativeQualityOverridesTheServers1080DefaultWithoutChangingTheSource() {
    val url = "https://example.org/selected-1440p.m3u8"
    val native = MainScreenViewModel.request(url, false, target, "native")
    assertTrue(native.preferences.hasMaxHeight())
    assertEquals(Int.MAX_VALUE, native.preferences.maxHeight)
    assertEquals(url, native.source.stream.url)
    assertTrue(native.preferences.subtitles.hasDisabled())
    assertTrue(native.preferences.preserveSource)
    val limited = MainScreenViewModel.request(url, false, target, "720")
    assertEquals(720, limited.preferences.maxHeight)
    assertFalse(limited.preferences.preserveSource)
  }

  @Test
  fun optimizedAllowsConversionAndNativeNeverGeneratesSubtitles() {
    val optimized =
      MainScreenViewModel.request("https://example.org/video", false, target, "optimized", "it")
    assertFalse(optimized.preferences.preserveSource)
    assertEquals(1080, optimized.preferences.maxHeight)
    assertTrue(optimized.preferences.subtitles.preferences.transcribeIfMissing)
    val native =
      MainScreenViewModel.request("https://example.org/video", false, target, "native", "it")
    assertTrue(native.preferences.preserveSource)
    assertFalse(native.preferences.subtitles.preferences.transcribeIfMissing)
    assertEquals(listOf("it"), native.preferences.subtitles.preferences.languagesList)
  }

  @Test
  fun previousNumericQualityChoicesBelongToOptimized() {
    for (saved in listOf("720", "1080", "2160", "1440", "optimized", "")) {
      assertEquals("optimized", playbackQuality(saved))
    }
    assertEquals("native", playbackQuality("native"))
  }

  @Test
  fun invalidInputsAreRejectedWithoutBeingRewritten() {
    for (url in
      listOf(
        "file:///sdcard/movie.mp4",
        "javascript:alert(1)",
        "https://u:p@example.org/video",
        "example.org",
      )) {
      assertThrows(IllegalArgumentException::class.java) {
        MainScreenViewModel.request(url, false, target, "1080")
      }
    }
    for (height in listOf("", "0", "1", "1080.5", "overflow")) {
      assertThrows(IllegalArgumentException::class.java) {
        MainScreenViewModel.request("https://example.org", false, target, height)
      }
    }
    assertThrows(IllegalArgumentException::class.java) {
      MainScreenViewModel.request("https://example.org", true, Target.getDefaultInstance(), "1080")
    }
  }

  @Test
  fun subtitleModesStayDistinctAtTheContract() {
    fun selection(value: String) =
      MainScreenViewModel.request("https://example.org/watch", true, target, "720", value)
        .preferences
        .subtitles
    assertTrue(selection("off").hasDisabled())
    assertEquals(listOf("en"), selection("auto").preferences.languagesList)
    assertEquals(listOf("it"), selection("it").preferences.languagesList)
    assertTrue(selection("it").preferences.transcribeIfMissing)
    val italian =
      MainScreenViewModel.request("https://example.org/watch", true, target, "720", "auto", "it")
    assertEquals(listOf("it"), italian.preferences.subtitles.preferences.languagesList)
    assertTrue(italian.preferences.subtitles.preferences.transcribeIfMissing)
    assertThrows(IllegalArgumentException::class.java) { selection("italian") }
  }
}
