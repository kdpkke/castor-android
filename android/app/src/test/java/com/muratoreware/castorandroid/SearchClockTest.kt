package com.muratoreware.castorandroid

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SearchClockTest {
  private val began = 50_000L
  private val clock = SearchClock(began)

  @Test
  fun aBrowserThatAnswersLeavesThePageThirtySeconds() {
    repeat(60) { clock.answeredAfter(40) }
    assertTrue(clock.open(began + 29_999))
    assertFalse(clock.open(began + 30_000))
  }

  @Test
  fun theTimeTheBrowserDidNotAnswerIsGivenBack() {
    clock.answeredAfter(12_000)
    assertEquals(began + 3_000, clock.at(began + 15_000))
    assertTrue(clock.open(began + 41_999))
    assertFalse(clock.open(began + 42_000))
  }

  @Test
  fun aBrowserThatNeverAnswersEndsTheSearchBeforeTheRequestIsGivenUp() {
    clock.answeredAfter(15_000)
    assertEquals(5_000L, clock.allowance)
    clock.answeredAfter(15_000)
    assertEquals(0L, clock.allowance)
    assertFalse(clock.open(began + 50_000))
  }
}
