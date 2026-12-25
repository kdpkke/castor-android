package com.muratoreware.castorandroid

import org.junit.Assert.assertEquals
import org.junit.Test

class PlayerStartsTest {
  // The moments, in milliseconds after the search began, at which the player is started. The search looks every
  // half second for 30 s, as BrowserPageSession does.
  private fun starts(connected: Long?, loaded: Long?, stopAfter: Int = Int.MAX_VALUE): List<Long> {
    val began = 50_000L
    val plan = PlayerStarts(began)
    fun seen(at: Long?, now: Long) = if (at != null && began + at <= now) began + at else 0L
    return (500L..30_000L step 500L).filter { passed ->
      val now = began + passed
      plan.due(now, seen(connected, now), seen(loaded, now)).also { due ->
        if (due && plan.next(now) == stopAfter) plan.stop()
      }
    }
  }

  @Test
  fun aQuickPageIsStartedAfterItsOwnPlayerHadItsTime() {
    assertEquals(listOf(4_000L, 10_000L, 16_000L), starts(connected = 300, loaded = 1_200))
  }

  // Times of a page on a busy phone: its document answered after 13.4 s and the player's frame loaded 4.4 s later.
  // Attempts at 4, 10 and 16 s were all spent before there was a player to tap.
  @Test
  fun aSlowPageKeepsItsAttemptsUntilThePlayerIsThere() {
    assertEquals(listOf(19_000L, 25_000L), starts(connected = 13_400, loaded = 17_830))
  }

  @Test
  fun aPageThatNeverFinishesLoadingIsStartedAnyway() {
    assertEquals(listOf(8_500L, 14_500L, 20_500L), starts(connected = 500, loaded = null))
  }

  @Test
  fun aPageThatNeverAnswersIsLeftAlone() {
    assertEquals(emptyList<Long>(), starts(connected = null, loaded = null))
  }

  @Test
  fun aPlayerThatPlaysIsNotStartedAgain() {
    assertEquals(listOf(4_000L), starts(connected = 300, loaded = 1_200, stopAfter = 1))
  }
}
