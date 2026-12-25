package com.muratoreware.castorandroid

// When Castor starts the player of a page that shows no stream by itself. Times are elapsed milliseconds; 0 means
// not yet. The attempts are few, so none is spent on a page that cannot take it: before the document answers, or
// while the frame that holds the player is still loading, a tap reaches nothing.
internal class PlayerStarts(private val started: Long) {
  private var attempts = 0
  private var last = 0L

  fun due(now: Long, connected: Long, loaded: Long): Boolean {
    if (attempts >= ATTEMPTS || connected == 0L) return false
    if (attempts > 0) return now - last >= EVERY
    // Some pages never finish loading, for instance behind an advertisement that does not answer.
    val ready = if (loaded != 0L) now - loaded >= SETTLE else now - connected >= LOADING
    return ready && now - started >= AFTER
  }

  // The number of the attempt made now, from 1.
  fun next(now: Long): Int {
    last = now
    return ++attempts
  }

  fun stop() {
    attempts = ATTEMPTS
  }

  private companion object {
    // A page's own player has this long to start before Castor starts it.
    const val AFTER = 4_000L
    const val EVERY = 6_000L
    const val ATTEMPTS = 3
    const val SETTLE = 1_000L
    const val LOADING = 8_000L
  }
}
