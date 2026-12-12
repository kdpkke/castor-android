package com.muratoreware.castorandroid.data

import castor.v1.CastOuterClass.*
import com.google.protobuf.Duration
import org.junit.Assert.*
import org.junit.Test

class PlaybackObservationTest {
  private fun observed(head: Playhead.Builder) =
    observation(
      CastStatus.newBuilder()
        .setCasting(CastingStatus.newBuilder().setAttempt(1).setPlayhead(head))
        .build()
    )

  // A speaker like the Gigaset has no pause of its own: the engine says so, and says when it prepares the video again
  // to resume it, so the app can tell the viewer to wait.
  @Test
  fun aDeviceWithNoPauseOfItsOwnAndItsResumeAreObserved() {
    val at = Duration.newBuilder().setSeconds(45)
    val paused = observed(Playhead.newBuilder().setPosition(at).setPaused(true).setPauseless(true))
    assertTrue("a pauseless device is seen as one", paused.pauseless)
    assertFalse("a paused device is not resuming", paused.resuming)
    val resuming = observed(Playhead.newBuilder().setPosition(at).setPauseless(true).setResuming(true))
    assertTrue("the resume of a pauseless device is seen", resuming.pauseless && resuming.resuming)
    val playing = observed(Playhead.newBuilder().setPosition(at))
    assertFalse("a device with a pause is neither", playing.pauseless || playing.resuming)
  }
}
