package com.muratoreware.castorandroid

// How long Castor looks for the streams of a page. Times are elapsed milliseconds. The time in which the browser
// itself did not answer is not counted, up to a limit: no request of the page moved meanwhile.
internal class SearchClock(private val started: Long) {
  private var held = 0L

  // What may still be left out of the count.
  val allowance: Long
    get() = ALLOWANCE - held

  // The browser took this long to answer. A short wait is ordinary work.
  fun answeredAfter(waited: Long) {
    if (waited >= BUSY) held += waited.coerceAtMost(allowance)
  }

  // The moment on this clock.
  fun at(now: Long): Long = now - held

  fun open(now: Long): Boolean = at(now) - started < SEARCH

  companion object {
    const val SEARCH = 30_000L
    // A request for a page is given up after a minute in all.
    const val ALLOWANCE = 20_000L
    private const val BUSY = 1_000L
  }
}
