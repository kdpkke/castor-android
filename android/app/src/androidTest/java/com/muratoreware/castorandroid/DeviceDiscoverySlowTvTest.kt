package com.muratoreware.castorandroid

import android.os.Build
import android.os.SystemClock
import androidx.test.platform.app.InstrumentationRegistry
import castor.v1.DeviceOuterClass.DeviceType
import java.net.DatagramPacket
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.MulticastSocket
import java.net.NetworkInterface
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import kotlin.concurrent.thread
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okhttp3.mockwebserver.SocketPolicy
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Test

// Three renderers answer one SSDP search: one describes itself at once, one takes two seconds, and one, which answers
// as the search is about to stop listening, never does.
class DeviceDiscoverySlowTvTest {
  private val instrumentation = InstrumentationRegistry.getInstrumentation()
  private val context = instrumentation.targetContext
  private val descriptions = MockWebServer()
  private var ssdp: MulticastSocket? = null
  private val searchedAt = AtomicLong()
  private val readAt = AtomicLong()

  @Before
  fun grant() {
    if (Build.VERSION.SDK_INT >= 37)
      instrumentation.uiAutomation
        .executeShellCommand("pm grant ${context.packageName} android.permission.ACCESS_LOCAL_NETWORK")
        .close()
  }

  @After
  fun close() {
    ssdp?.close()
    descriptions.shutdown()
  }

  @Test(timeout = 60_000)
  fun aSlowTvIsFoundAndOneThatNeverDescribesItselfHidesNoOther() = runBlocking<Unit> {
    val interfaces =
      NetworkInterface.getNetworkInterfaces().toList().filter { link ->
        link.isUp && !link.isLoopback && link.supportsMulticast() && link.inetAddresses.toList().any { it is Inet4Address }
      }
    val address =
      interfaces.firstOrNull { it.name.startsWith("wlan") }?.inetAddresses?.toList()?.firstOrNull { it is Inet4Address }
    assumeTrue("This test needs the phone on Wi-Fi", address != null)
    descriptions.dispatcher =
      object : Dispatcher() {
        override fun dispatch(request: RecordedRequest): MockResponse {
          val tv = request.path!!.removePrefix("/")
          if (tv == "quick") readAt.compareAndSet(0, SystemClock.elapsedRealtime())
          if (tv == "silent") return MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
          return MockResponse()
            .setHeader("Content-Type", "text/xml; charset=utf-8")
            .setHeadersDelay(if (tv == "slow") 2_000 else 0, TimeUnit.MILLISECONDS)
            .setBody(
              """<root xmlns="urn:schemas-upnp-org:device-1-0"><device><deviceType>$RENDERER</deviceType><friendlyName>$PREFIX$tv</friendlyName><UDN>uuid:$PREFIX$tv</UDN></device></root>"""
            )
        }
      }
    descriptions.start(InetAddress.getByName("0.0.0.0"), 0)
    val socket =
      runCatching {
          MulticastSocket(null).apply {
            reuseAddress = true
            bind(InetSocketAddress(1900))
            for (link in interfaces) runCatching { joinGroup(InetSocketAddress("239.255.255.250", 1900), link) }
          }
        }
        .getOrNull()
    assumeTrue("Another app holds the SSDP port on this phone", socket != null)
    ssdp = socket
    answer(socket!!, address!!.hostAddress!!)

    val started = SystemClock.elapsedRealtime()
    val found = DeviceDiscovery(context).find()
    val took = SystemClock.elapsedRealtime() - started
    assertTrue("No multicast search reached the fixture", searchedAt.get() > 0)
    assertEquals(
      listOf("quick", "slow"),
      found
        .filter { it.type == DeviceType.DEVICE_TYPE_DLNA && it.name.startsWith(PREFIX) }
        .map { it.name.removePrefix(PREFIX) }
        .sorted(),
    )
    // The engine gives a search five seconds, and hears nothing of one that takes longer.
    assertTrue("The search took $took ms", took < 5_000)
    // A description is read as its TV answers, not once the search has stopped listening, 2.2 s later.
    val waited = readAt.get() - searchedAt.get()
    assertTrue("The quick TV was read $waited ms after it answered", waited in 0..1_500)
  }

  private fun answer(socket: MulticastSocket, host: String) {
    val answered = AtomicBoolean()
    thread(isDaemon = true) {
      val buffer = ByteArray(2048)
      while (!socket.isClosed) {
        val packet = DatagramPacket(buffer, buffer.size)
        try {
          socket.receive(packet)
        } catch (_: java.io.IOException) {
          break
        }
        val search = String(packet.data, 0, packet.length)
        if (!search.startsWith("M-SEARCH") || !search.contains("239.255.255.250") || !search.contains(RENDERER)) continue
        if (!answered.compareAndSet(false, true)) continue
        val to = packet.socketAddress
        fun send(tv: String) {
          val bytes =
            ("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=1800\r\nEXT:\r\nLOCATION: http://$host:${descriptions.port}/$tv\r\n" +
                "SERVER: fixture\r\nST: $RENDERER\r\nUSN: uuid:$PREFIX$tv::$RENDERER\r\n\r\n")
              .toByteArray()
          runCatching { socket.send(DatagramPacket(bytes, bytes.size, to)) }
        }
        searchedAt.set(SystemClock.elapsedRealtime())
        send("quick")
        send("slow")
        thread(isDaemon = true) {
          Thread.sleep(2_050)
          send("silent")
        }
      }
    }
  }

  private companion object {
    const val RENDERER = "urn:schemas-upnp-org:device:MediaRenderer:1"
    const val PREFIX = "castor-slow-fixture-"
  }
}
