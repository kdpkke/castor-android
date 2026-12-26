package com.muratoreware.castorandroid.ui.main

import castor.v1.CastOuterClass.Cast

// Synthetic single-session state for browser, theme and control fixtures.
internal fun castingScreenState(
  ready: Boolean = true,
  castId: String,
  activeCast: Cast = Cast.newBuilder().setId(castId).build(),
  phase: CastPhase = CastPhase.Connecting,
  playback: PlaybackUiState = PlaybackUiState(),
) =
  MainScreenUiState(
    ready = ready,
    sessions =
      listOf(
        CastSessionUiState(activeCast.toBuilder().setId(castId).build(), phase, playback = playback)
      ),
    selectedCastId = castId,
  )

// Waits for what the next search brings. The pause between two searches passes on the test's clock, which waitUntil moves
// by a frame at a time: an emulator slow to draw ran out of seconds before the pause was over.
internal fun androidx.compose.ui.test.junit4.ComposeTestRule.untilLooking(condition: () -> Boolean) {
  val deadline = android.os.SystemClock.elapsedRealtime() + 60_000
  while (!condition()) {
    check(android.os.SystemClock.elapsedRealtime() < deadline) { "No search brought it within a minute" }
    mainClock.advanceTimeBy(250)
    waitForIdle()
  }
}
