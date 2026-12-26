package com.muratoreware.castorandroid.ui.main

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.test.platform.app.InstrumentationRegistry
import castor.v1.CastOuterClass.*
import castor.v1.DeviceOuterClass.*
import com.muratoreware.castorandroid.data.Rpc
import com.muratoreware.castorandroid.theme.CastorTheme
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.channels.Channel
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test

// Castor opened again with the TV of last time saved, and a cast asked for at once: each search ends when the test
// says what it found, and the engine records the casts it is asked for.
class WaitingForTvTest {
  @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

  private val context
    get() = InstrumentationRegistry.getInstrumentation().targetContext

  private val chosen = chromecast("Living room TV", "192.0.2.10")
  private val other = chromecast("Bedroom TV", "192.0.2.20")
  private val answers = Channel<List<Device>>(Channel.UNLIMITED)
  private val begun = AtomicInteger()
  private val casts = CopyOnWriteArrayList<CastRequest>()
  private val server = MockWebServer()
  private lateinit var model: MainScreenViewModel

  private fun chromecast(name: String, host: String) =
    Device.newBuilder()
      .setId("chromecast:$name")
      .setName(name)
      .setType(DeviceType.DEVICE_TYPE_CHROMECAST)
      .setAddress("$host:8009")
      .build()

  @Before
  fun openWithTheTvOfLastTime() {
    context.getSharedPreferences("casting-options", 0).edit().clear().commit()
    CastOptions(context).television(SavedTv(chosen))
    server.dispatcher =
      object : Dispatcher() {
        override fun dispatch(request: RecordedRequest): MockResponse {
          val body =
            when (request.path) {
              "/castor.v1.CastService/ListCasts" -> ListCastsResponse.getDefaultInstance().toByteArray()
              "/castor.v1.CastService/Cast" -> {
                casts += CastRequest.parseFrom(request.body.readByteArray())
                CastResponse.newBuilder().setCastId("new-cast").build().toByteArray()
              }
              else -> return MockResponse().setResponseCode(404)
            }
          return MockResponse().setHeader("Content-Type", "application/proto").setBody(Buffer().write(body))
        }
      }
    server.start()
    model = MainScreenViewModel()
    model.searchWith {
      begun.incrementAndGet()
      answers.receive()
    }
    compose.setContent { CastorTheme { MainScreen(model, null, "https://example.org/video.mp4", {}) } }
    compose.runOnIdle { model.connect(Rpc(server.url("/").toString().removeSuffix("/"), "fixture")) }
    compose.waitUntil(10_000) { model.uiState.value.ready && begun.get() == 1 }
  }

  @After
  fun close() {
    compose.runOnIdle { model.connect(null) }
    server.shutdown()
    context.getSharedPreferences("casting-options", 0).edit().clear().commit()
  }

  // The search now running ends with what it found, and the next one begins unless Castor has stopped looking.
  private fun found(vararg devices: Device, next: Boolean = true) {
    val before = begun.get()
    answers.trySend(devices.toList())
    if (next) compose.waitUntil(10_000) { begun.get() > before }
    compose.waitForIdle()
  }

  private fun shown(tag: String) = compose.onAllNodesWithTag(tag).fetchSemanticsNodes().isNotEmpty()

  private fun askToCast() {
    compose.waitUntil(10_000) {
      compose.onAllNodes(hasTestTag("cast-action") and isEnabled()).fetchSemanticsNodes().isNotEmpty()
    }
    compose.onNodeWithTag("cast-action").performClick()
    compose.waitForIdle()
  }

  private fun assertCastTo(device: Device) {
    compose.waitUntil(10_000) { casts.isNotEmpty() }
    assertEquals(device.id, casts.single().target.deviceId)
    assertEquals(device.id, CastOptions(context).television()?.id)
    compose.waitForIdle()
    assertTrue(!shown("waiting-tv") && !shown("missing-tv"))
  }

  @Test
  fun theCastWaitsForTheTvOfLastTimeAndStartsByItselfOnceItIsFound() {
    askToCast()
    assertTrue(shown("waiting-tv"))
    // Missed once, as a TV saving power can be: Castor still waits, and says nothing of other TVs.
    found(other)
    assertTrue(shown("waiting-tv") && !shown("missing-tv"))
    assertTrue(casts.isEmpty())
    found(other, chosen, next = false)
    assertCastTo(chosen)
  }

  @Test
  fun aTvMissedTwiceOpensThePickerAndAnotherChosenThereIsCastTo() {
    askToCast()
    found(other)
    found(other)
    assertTrue(shown("missing-tv") && !shown("waiting-tv"))
    assertTrue(casts.isEmpty())
    compose.onNodeWithTag("receiver-tv-192.0.2.20").performScrollTo().performClick()
    compose.onNodeWithTag("receiver-protocol-${DeviceType.DEVICE_TYPE_CHROMECAST_VALUE}").performClick()
    assertCastTo(other)
  }

  @Test
  fun aTvThatAnswersWhileThePickerAsksForAnotherIsStillCastToUnlessOneIsBeingChosen() {
    askToCast()
    found(other)
    found(other)
    compose.onNodeWithTag("receiver-tv-192.0.2.20").performScrollTo().performClick()
    compose.onNodeWithTag("receiver-back").assertExists()
    // The user is choosing how to reach the other TV: nothing starts under their finger.
    found(other, chosen)
    assertTrue(casts.isEmpty())
    compose.onNodeWithTag("receiver-back").performScrollTo().performClick()
    assertCastTo(chosen)
  }

  @Test
  fun aCastNoLongerWaitedForDoesNotStartWhenTheTvAnswers() {
    askToCast()
    compose.onNodeWithTag("waiting-tv-cancel").performClick()
    compose.waitForIdle()
    assertTrue(!shown("waiting-tv"))
    found(chosen, next = false)
    compose.mainClock.advanceTimeBy(10_000)
    compose.waitForIdle()
    assertTrue(casts.isEmpty())
    // Found by then, the TV is cast to at once when asked again.
    askToCast()
    assertCastTo(chosen)
  }

  @Test
  fun closingThePickerThatAsksForAnotherTvGivesUpTheCast() {
    askToCast()
    found(other)
    found(other)
    compose.onNodeWithContentDescription(context.getString(com.muratoreware.castorandroid.R.string.close)).performClick()
    compose.waitUntil(10_000) { !shown("missing-tv") }
    compose.waitForIdle()
    assertTrue(!shown("waiting-tv"))
    val searches = begun.get()
    compose.mainClock.advanceTimeBy(20_000)
    assertEquals(searches, begun.get())
    assertTrue(casts.isEmpty())
  }
}
