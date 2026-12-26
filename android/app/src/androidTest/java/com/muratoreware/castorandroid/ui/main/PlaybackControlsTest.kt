package com.muratoreware.castorandroid.ui.main

import android.content.res.Configuration
import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.compose.runtime.*
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.unit.Density
import androidx.core.view.WindowCompat
import androidx.lifecycle.Lifecycle
import androidx.test.platform.app.InstrumentationRegistry
import castor.v1.CastOuterClass.*
import castor.v1.DeviceOuterClass.*
import castor.v1.StreamOuterClass.Stream
import com.muratoreware.castorandroid.R
import com.muratoreware.castorandroid.theme.AppTheme
import com.muratoreware.castorandroid.theme.CastorTheme
import java.io.File
import java.util.Locale
import java.util.concurrent.atomic.AtomicInteger
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test

class PlaybackControlsTest {
  @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
  private val ready =
    PlaybackUiState(
      positionMs = 30_000,
      durationMs = 600_000,
      canPause = true,
      canSeek = true,
      available = true,
    )

  @Test
  fun theTimeMovesAtEachSecondBetweenTwoReportsAndStopsWhenPaused() {
    val state = mutableStateOf(ready.copy(clock = PlaybackClock(30_000, PlaybackClock.now(), true)))
    compose.setContent { CastorTheme { PlaybackControls(state.value, true, {}, {}, {}) } }
    fun shown() =
      compose
        .onNodeWithTag("playback-position")
        .fetchSemanticsNode()
        .config[androidx.compose.ui.semantics.SemanticsProperties.Text]
        .joinToString("")
    val seen = linkedSetOf<String>()
    compose.waitUntil(8000) { seen.add(shown()); "0:33" in seen }
    // Nothing more was heard of the TV, and every second was shown.
    assertEquals(listOf("0:30", "0:31", "0:32", "0:33"), seen.toList())
    compose.runOnIdle { state.value = state.value.copy(paused = true, clock = PlaybackClock(33_000, PlaybackClock.now(), false)) }
    compose.waitForIdle()
    Thread.sleep(1500)
    compose.mainClock.advanceTimeBy(1500)
    assertEquals("0:33", shown())
  }

  @Test
  fun tapSeeksOnceAndHoldStopsAtRelease() {
    val steps = AtomicInteger()
    compose.setContent {
      CastorTheme {
        PlaybackControls(ready, true, {}, { steps.addAndGet(if (it > 0) 1 else -1) }, {})
      }
    }
    val forward = compose.onNodeWithTag("playback-forward")
    forward.performClick()
    assertEquals(1, steps.get())
    forward.performTouchInput { down(center) }
    compose.waitUntil(5000) { steps.get() >= 4 }
    forward.performTouchInput { up() }
    compose.waitForIdle()
    val released = steps.get()
    compose.mainClock.advanceTimeBy(1500)
    compose.waitForIdle()
    assertEquals("Holding stopped on release without a final extra tap", released, steps.get())
    compose.onNodeWithTag("playback-back").performClick()
    assertEquals(released - 1, steps.get())
  }

  @Test
  fun cancelledHoldAndBackgroundNeverKeepSeeking() {
    val steps = AtomicInteger()
    compose.setContent {
      CastorTheme { PlaybackControls(ready, true, {}, { steps.incrementAndGet() }, {}) }
    }
    val forward = compose.onNodeWithTag("playback-forward")
    forward.performTouchInput { down(center) }
    compose.waitUntil(5000) { steps.get() >= 2 }
    forward.performTouchInput { cancel() }
    compose.waitForIdle()
    val cancelled = steps.get()
    compose.mainClock.advanceTimeBy(1200)
    assertEquals(cancelled, steps.get())
    forward.performTouchInput { down(center) }
    compose.waitUntil(5000) { steps.get() > cancelled }
    compose.activityRule.scenario.moveToState(Lifecycle.State.CREATED)
    val background = steps.get()
    compose.mainClock.advanceTimeBy(1200)
    assertEquals("A hidden app kept seeking", background, steps.get())
    compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
  }

  @Test
  fun pauseIsUnavailableDuringSeekAndReturnsWhenTheSeekCompletes() {
    val state = mutableStateOf(ready.copy(seekTargetMs = 120_000))
    val pauses = AtomicInteger()
    compose.setContent {
      CastorTheme { PlaybackControls(state.value, true, { pauses.incrementAndGet() }, {}, {}) }
    }
    compose.onNodeWithTag("playback-pause").assertIsNotEnabled()
    compose.onNodeWithTag("playback-forward").assertIsEnabled()
    compose.onNodeWithTag("playback-timeline").assertIsEnabled()
    compose.runOnIdle { state.value = ready.copy(positionMs = 120_000) }
    compose.onNodeWithTag("playback-pause").assertIsEnabled().performClick()
    assertEquals(1, pauses.get())
  }

  // The Gigaset has no pause of its own: Castor stops it, and resuming takes a few seconds. The screen says so in one line
  // while it is paused, and keeps moving until the device plays again.
  @Test
  fun aDeviceWithNoPauseOfItsOwnSaysResumingTakesSecondsAndMovesUntilItPlays() {
    val state = mutableStateOf(ready.copy(paused = true, pauseless = true))
    val pauses = AtomicInteger()
    compose.setContent {
      CastorTheme { PlaybackControls(state.value, true, { pauses.incrementAndGet() }, {}, {}) }
    }
    val notice = compose.activity.getString(R.string.playback_pauseless)
    val hint = compose.activity.getString(R.string.playback_hold_hint)
    val moving = hasProgressBarRangeInfo(ProgressBarRangeInfo.Indeterminate)
    val pause = compose.onNodeWithTag("playback-pause")
    compose.onNodeWithTag("playback-hint").assertTextEquals(notice)
    pause.assertIsEnabled()
    assertEquals(0, compose.onAllNodes(moving).fetchSemanticsNodes().size)

    compose.runOnIdle { state.value = state.value.copy(changingPause = true) }
    compose.onNodeWithTag("playback-hint").assertTextEquals(notice)
    pause.assertIsNotEnabled()
    compose.onNode(moving).assertExists()

    compose.runOnIdle {
      state.value = state.value.copy(changingPause = false, paused = false, resuming = true)
    }
    compose.onNodeWithTag("playback-hint").assertTextEquals(notice)
    pause.assertIsNotEnabled()
    compose.onNode(moving).assertExists()

    compose.runOnIdle { state.value = state.value.copy(resuming = false) }
    compose.onNodeWithTag("playback-hint").assertTextEquals(hint)
    pause.assertIsEnabled().performClick()
    assertEquals(1, pauses.get())
    assertEquals(0, compose.onAllNodes(moving).fetchSemanticsNodes().size)
  }

  @Test
  fun anErrorCancelsTheHeldGestureWithoutDisablingOtherControls() {
    val state = mutableStateOf(ready)
    val steps = AtomicInteger()
    compose.setContent {
      CastorTheme { PlaybackControls(state.value, true, {}, { steps.incrementAndGet() }, {}) }
    }
    val forward = compose.onNodeWithTag("playback-forward")
    forward.performTouchInput { down(center) }
    compose.waitUntil(5000) { steps.get() >= 2 }
    compose.runOnIdle { state.value = ready.copy(error = "receiver seek failed") }
    compose.waitForIdle()
    val failed = steps.get()
    compose.mainClock.advanceTimeBy(1500)
    assertEquals(failed, steps.get())
    compose.onNodeWithTag("playback-pause").assertIsEnabled()
    forward.performTouchInput { up() }
    forward.performClick()
    assertEquals(failed + 1, steps.get())
  }

  @Test
  fun unknownStateAndLiveMediaDoNotOfferFakeSeekControls() {
    val state = mutableStateOf(PlaybackUiState())
    val steps = AtomicInteger()
    compose.setContent {
      CastorTheme { PlaybackControls(state.value, true, {}, { steps.incrementAndGet() }, {}) }
    }
    compose.onNodeWithTag("playback-forward").assertIsNotEnabled()
    compose.onNodeWithTag("playback-pause").assertIsNotEnabled()
    compose.onNodeWithTag("playback-position").assertTextEquals("--:--")
    compose.runOnIdle { state.value = ready.copy(durationMs = null, canSeek = false) }
    compose.onNodeWithTag("playback-pause").assertIsEnabled()
    compose.onNodeWithTag("playback-forward").assertIsNotEnabled()
    compose.onNodeWithTag("playback-timeline").assertDoesNotExist()
    assertEquals(0, steps.get())
  }

  // Before the device took the cast, Castor is still reading a slow site: the screen says so and keeps moving,
  // instead of waiting for controls that cannot come yet.
  @Test
  fun castorSaysItIsLoadingUntilTheDeviceTookTheCast() {
    val model = MainScreenViewModel()
    val speaker =
      Cast.newBuilder()
        .setId("loading-fixture")
        .setDevice(
          Device.newBuilder()
            .setName("Kitchen speaker")
            .setAddress("http://192.0.2.66:49152/description.xml")
            .setType(DeviceType.DEVICE_TYPE_DLNA)
        )
        .setSource(
          Source.newBuilder().setStream(Stream.newBuilder().setUrl("https://example.test/video.mp4"))
        )
    fun casting(status: CastingStatus.Builder) =
      castingScreenState(
        castId = "loading-fixture",
        activeCast = speaker.setStatus(CastStatus.newBuilder().setCasting(status)).build(),
        phase = CastPhase.Casting,
      )
    model.uiState.value = casting(CastingStatus.newBuilder().setAttempt(1))
    compose.setContent { CastorTheme { MainScreen(model, null, "", {}) } }
    val loading = compose.activity.getString(R.string.playback_loading)
    val waiting = compose.activity.getString(R.string.playback_waiting)
    val moving = hasProgressBarRangeInfo(ProgressBarRangeInfo.Indeterminate)
    compose.onNodeWithText(loading).assertExists()
    compose.onNodeWithText(waiting).assertDoesNotExist()
    val whileLoading = compose.onAllNodes(moving).fetchSemanticsNodes().size
    assertTrue("nothing moves while Castor loads the video", whileLoading > 0)

    compose.runOnIdle {
      model.uiState.value =
        casting(
          CastingStatus.newBuilder()
            .setAttempt(1)
            .setHandover(Handover.newBuilder().setFidelity(Fidelity.FIDELITY_ORIGINAL_TRACKS))
        )
    }
    compose.onNodeWithText(waiting).assertExists()
    compose.onNodeWithText(loading).assertDoesNotExist()
    assertEquals(whileLoading - 1, compose.onAllNodes(moving).fetchSemanticsNodes().size)
  }

  @Test
  fun capturesNativeControlsInBothLanguagesThemesAndLargeText() {
    val context = InstrumentationRegistry.getInstrumentation().targetContext
    val screen = InstrumentationRegistry.getArguments().getString("screenClass") ?: "phone"
    val model = MainScreenViewModel()
    val device =
      Device.newBuilder()
        .setName("Living room TV")
        .setAddress("192.0.2.65:8009")
        .setType(DeviceType.DEVICE_TYPE_CHROMECAST)
    val active =
      Cast.newBuilder()
        .setId("controls-visual-fixture")
        .setDevice(device)
        .setSource(
          Source.newBuilder()
            .setStream(Stream.newBuilder().setUrl("https://example.test/video.mp4"))
        )
        .build()
    model.uiState.value =
      castingScreenState(
        ready = true,
        castId = active.id,
        activeCast = active,
        phase = CastPhase.Casting,
        playback = ready.copy(positionMs = 83_000, durationMs = 683_000),
      )
    var dark by mutableStateOf(true)
    var italian by mutableStateOf(false)
    var scale by mutableFloatStateOf(1f)
    compose.setContent {
      val configuration =
        Configuration(LocalConfiguration.current).apply {
          uiMode =
            (uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or
              if (dark) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
          setLocale(if (italian) Locale.ITALIAN else Locale.ENGLISH)
        }
      CompositionLocalProvider(
        LocalConfiguration provides configuration,
        LocalContext provides context.createConfigurationContext(configuration),
        LocalDensity provides Density(LocalDensity.current.density, scale),
      ) {
        CastorTheme(AppTheme.System) { MainScreen(model, null, "", {}, theme = AppTheme.System) }
      }
    }
    fun capture(name: String) {
      compose.onNodeWithTag("playback-forward").assertIsDisplayed()
      compose.onNodeWithTag("cast-action").assertIsDisplayed()
      compose.runOnUiThread {
        WindowCompat.getInsetsController(compose.activity.window, compose.activity.window.decorView)
          .apply {
            isAppearanceLightStatusBars = !dark
            isAppearanceLightNavigationBars = !dark
          }
      }
      android.os.SystemClock.sleep(250)
      val file = File(context.getExternalFilesDir(null), "controls-review/$name.png")
      file.parentFile!!.mkdirs()
      val bitmap = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()!!
      try {
        file.outputStream().use { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }
      } finally {
        bitmap.recycle()
      }
    }
    capture("controls-$screen-dark")
    compose.runOnIdle { dark = false }
    capture("controls-$screen-light")
    compose.runOnIdle { italian = true }
    capture("controls-$screen-italian")
    compose.runOnIdle {
      scale = 1.5f
      dark = true
    }
    compose.onNodeWithTag("playback-forward").performScrollTo()
    capture("controls-$screen-large-type")
  }
}
