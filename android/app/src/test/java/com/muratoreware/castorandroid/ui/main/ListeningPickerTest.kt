package com.muratoreware.castorandroid.ui.main

import castor.v1.DeviceOuterClass.Device
import castor.v1.DeviceOuterClass.DeviceType
import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test

// The searches the TV picker makes while it is open. Each takes four seconds, as a real one does, with a second between.
@OptIn(ExperimentalCoroutinesApi::class)
class ListeningPickerTest {
  private val dispatcher = StandardTestDispatcher()
  private val living = tv("living", "192.0.2.10:8009")
  private val bedroom = tv("bedroom", "192.0.2.20:8009")

  // What is on the network now, and how many searches began and ended.
  private var network: () -> List<Device> = { emptyList() }
  private var begun = 0
  private var ended = 0

  @Before fun setUp() = Dispatchers.setMain(dispatcher)

  @After fun tearDown() = Dispatchers.resetMain()

  private fun tv(id: String, address: String) =
    Device.newBuilder()
      .setId("chromecast:$id")
      .setName(id)
      .setAddress(address)
      .setType(DeviceType.DEVICE_TYPE_CHROMECAST)
      .build()

  private fun model() =
    MainScreenViewModel().apply {
      searchWith {
        begun++
        delay(4_000)
        network().also { ended++ }
      }
    }

  private fun TestScope.pass(millis: Long) {
    advanceTimeBy(millis)
    runCurrent()
  }

  @Test
  fun aTvTurnedOnWhileThePickerIsOpenAppearsByItselfAndTheListIsNeverHidden() = runTest(dispatcher) {
    val model = model()
    network = { listOf(living) }
    val picker = launch { model.listen() }
    pass(4_000)
    assertEquals(listOf(living), model.uiState.value.devices)
    assertFalse(model.uiState.value.listened)

    network = { listOf(bedroom, living) }
    pass(2_000)
    // The next search runs, and what was found stays on screen meanwhile.
    assertEquals(2, begun)
    model.uiState.value.let {
      assertTrue(it.discoveryComplete && !it.discovering)
      assertEquals(listOf(living), it.devices)
    }
    pass(3_000)
    assertEquals(listOf(living, bedroom), model.uiState.value.devices)
    assertTrue(model.uiState.value.listened)
    picker.cancel()
  }

  @Test
  fun closingThePickerEndsTheSearchRunningAndStartsNoOther() = runTest(dispatcher) {
    val model = model()
    network = { listOf(living) }
    val picker = launch { model.listen() }
    pass(6_000)
    assertEquals(2, begun)
    assertEquals(1, ended)
    picker.cancel()
    pass(60_000)
    assertEquals(2, begun)
    assertEquals(1, ended)
    assertEquals(listOf(living), model.uiState.value.devices)
  }

  @Test
  fun aTvMissedByThreeSearchesInARowLeavesTheList() = runTest(dispatcher) {
    val model = model()
    network = { listOf(living, bedroom) }
    val picker = launch { model.listen() }
    pass(4_000)
    network = { listOf(bedroom) }
    pass(10_000)
    assertEquals(listOf(living, bedroom), model.uiState.value.devices)
    pass(5_000)
    assertEquals(listOf(bedroom), model.uiState.value.devices)
    picker.cancel()
  }

  @Test
  fun aSearchThatFailsKeepsTheTvsFoundAndSaysSoOnlyWhenNoneIsLeft() = runTest(dispatcher) {
    val model = model()
    network = { listOf(living) }
    val picker = launch { model.listen() }
    pass(4_000)
    network = { throw IOException("No Wi-Fi") }
    pass(5_000)
    assertEquals(listOf(living), model.uiState.value.devices)
    assertNull(model.uiState.value.discoveryError)
    pass(10_000)
    assertEquals(emptyList<Device>(), model.uiState.value.devices)
    assertEquals("No Wi-Fi", model.uiState.value.discoveryError)
    // It goes on looking: back on Wi-Fi, the TV and no error.
    network = { listOf(living) }
    pass(5_000)
    assertEquals(listOf(living), model.uiState.value.devices)
    assertNull(model.uiState.value.discoveryError)
    picker.cancel()
  }

  @Test
  fun whatWasFoundTenMinutesAgoSaysNothingOfTheTvNow() = runTest(dispatcher) {
    val model = model()
    network = { listOf(living) }
    assertFalse(model.foundLongAgo())
    model.discover()
    pass(4_000)
    val now = System.currentTimeMillis()
    assertFalse(model.foundLongAgo(now + 9 * 60_000))
    assertTrue(model.foundLongAgo(now + 10 * 60_000))
  }

  @Test
  fun aSearchTheUserAsksForReplacesTheOneRunningAndListeningGoesOnAfterIt() = runTest(dispatcher) {
    val model = model()
    network = { listOf(living) }
    val picker = launch { model.listen() }
    pass(6_000)
    assertEquals(2, begun)
    model.discover(restart = true)
    runCurrent()
    assertEquals(3, begun)
    assertTrue(model.uiState.value.discovering)
    network = { listOf(bedroom) }
    pass(4_000)
    // The replaced search never ended, and nothing of it is left in the new list.
    assertEquals(2, ended)
    assertEquals(listOf(bedroom), model.uiState.value.devices)
    pass(1_000)
    assertEquals(4, begun)
    picker.cancel()
  }
}
