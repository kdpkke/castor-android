package com.muratoreware.castorandroid

import castor.v1.DeviceOuterClass.Device
import castor.v1.DeviceOuterClass.DeviceType
import java.net.InetAddress
import java.net.ServerSocket
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.*
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.SocketPolicy
import org.junit.Assert.*
import org.junit.Test

class DeviceDiscoveryTest {
  @Test
  fun discoveryPrefersANeighbourOverATranslatedAddressAndKeepsTheScopedAddressLast() {
    val v4 = InetAddress.getByName("192.0.2.4")
    val v6 = InetAddress.getByName("2001:db8::4")
    val local = InetAddress.getByName("fe80::4")
    val addresses = listOf(local, v4, v6)
    assertEquals(v6, DeviceDiscovery.preferredAddress(addresses) { it == v6 || it == local })
    assertEquals(v4, DeviceDiscovery.preferredAddress(addresses) { true })
    assertEquals(v4, DeviceDiscovery.preferredAddress(addresses) { false })
    assertEquals(local, DeviceDiscovery.preferredAddress(listOf(local)) { false })
    assertNull(DeviceDiscovery.preferredAddress(emptyList()) { false })
  }

  private val id = "11223344556677889900aabbccddeeff"

  private fun remembered(port: Int) =
    Device.newBuilder()
      .setId("chromecast:$id")
      .setName("Saved TV")
      .setAddress("127.0.0.1:$port")
      .setType(DeviceType.DEVICE_TYPE_CHROMECAST)
      .build()

  private fun client(server: MockWebServer) =
    DeviceDiscovery.knownClient.newBuilder()
      .addInterceptor { chain ->
        assertEquals(8008, chain.request().url.port)
        assertEquals("/setup/eureka_info", chain.request().url.encodedPath)
        chain.proceed(chain.request().newBuilder().url(server.url("/setup/eureka_info")).build())
      }
      .build()

  @Test(timeout = 15_000)
  fun aKnownTvIsConfirmedByUuidAndCastPortWithoutAnMdnsAnnouncement() = runBlocking {
    MockWebServer().use { info ->
      ServerSocket(0).use { cast ->
        info.enqueue(
          MockResponse().setHeadersDelay(1200, TimeUnit.MILLISECONDS)
            .setBody("""{"name":"Current TV","ssdp_udn":"11223344-5566-7788-9900-aabbccddeeff"}""")
        )
        val saved = remembered(cast.localPort)
        val found = DeviceDiscovery.rememberedChromecast(saved, client(info))
        assertNotNull("An online, identity-verified TV must survive a missing multicast announcement", found)
        assertEquals(id, found!!.id)
        assertEquals(saved.address, found.address)
        assertEquals("Current TV", found.name)
        assertEquals(DeviceType.DEVICE_TYPE_CHROMECAST, found.type)
        assertEquals("chromecast:$id", saved.id)
      }
    }
  }

  @Test(timeout = 15_000)
  fun aTvThatClosedTheConnectionOfTheLastSearchAnswersTheNextOne() = runBlocking {
    // The open picker asks again every few seconds: a connection kept from one search may be closed by the next.
    MockWebServer().use { info ->
      ServerSocket(0).use { cast ->
        repeat(2) {
          info.enqueue(
            MockResponse()
              .setSocketPolicy(SocketPolicy.DISCONNECT_AT_END)
              .setBody("""{"name":"Living room","ssdp_udn":"$id"}""")
          )
        }
        val client = client(info)
        for (search in 1..2) {
          assertNotNull("Search $search", DeviceDiscovery.chromecastAt("127.0.0.1", cast.localPort, client))
          delay(300)
        }
      }
    }
  }

  @Test(timeout = 15_000)
  fun aReusedAddressOrInvalidDescriptionCannotImpersonateTheSavedTv() = runBlocking {
    for (body in listOf(
      """{"name":"Saved TV","ssdp_udn":"ffeeddcc-bbaa-0099-8877-665544332211"}""",
      """{"name":"Saved TV"}""",
      "<html>not a receiver</html>",
      "x".repeat(65_537),
    )) {
      MockWebServer().use { info ->
        info.enqueue(MockResponse().setBody(body))
        assertNull(DeviceDiscovery.rememberedChromecast(remembered(8009), client(info)))
      }
    }
  }

  @Test(timeout = 15_000)
  fun aTypedAddressIsNamedByTheIdentityItsChromecastReports() = runBlocking {
    MockWebServer().use { info ->
      ServerSocket(0).use { cast ->
        info.enqueue(
          MockResponse().setBody("""{"name":"Living room","ssdp_udn":"A1B2C3D4-0000-4000-8000-00000000C0DE"}""")
        )
        val found = DeviceDiscovery.chromecastAt("127.0.0.1", cast.localPort, client(info))!!
        assertEquals("a1b2c3d400004000800000000000c0de", found.id)
        assertEquals("Living room", found.name)
        assertEquals("127.0.0.1:${cast.localPort}", found.address)
        assertEquals(DeviceType.DEVICE_TYPE_CHROMECAST, found.type)
        info.enqueue(MockResponse().setBody("""{"name":"No identity"}"""))
        assertNull(DeviceDiscovery.chromecastAt("127.0.0.1", cast.localPort, client(info)))
      }
    }
  }

  @Test
  fun theEngineLookingForADeviceFoundLatelyIsAnsweredWithWhatWasFoundWithoutASearch() {
    val tv =
      Device.newBuilder()
        .setId("uuid:00000000-0000-4000-8000-0000000000aa::urn:schemas-upnp-org:device:MediaRenderer:1")
        .setName("Living room")
        .setType(DeviceType.DEVICE_TYPE_DLNA)
        .setAddress("http://192.0.2.20:1177/")
        .build()
    val wanted = "dlna:${tv.id}"
    val minute = 60_000L
    val seen = DeviceDiscovery.seenAfter(emptyList(), listOf(tv), now = 0)
    assertEquals(listOf(tv), DeviceDiscovery.foundLately(wanted, seen, now = 9 * minute))
    // Past the ten minutes the engine itself trusts a device it saw, or for another device, a search runs.
    assertNull(DeviceDiscovery.foundLately(wanted, seen, now = 10 * minute))
    assertNull(DeviceDiscovery.foundLately("dlna:uuid:another", seen, now = minute))
    // Every device, as it is now, is always searched for.
    assertNull(DeviceDiscovery.foundLately("", seen, now = minute))
    assertNull(DeviceDiscovery.foundLately(wanted, emptyList(), now = minute))

    // The picker still lists a TV its last search missed: a cast to it is answered too, for as long as when it was
    // found allows, and at the address it was last found at.
    val other = tv.toBuilder().setId("uuid:other").setAddress("http://192.0.2.30:1177/").build()
    val missed = DeviceDiscovery.seenAfter(seen, listOf(other), now = 5 * minute)
    assertEquals(listOf(other, tv), DeviceDiscovery.foundLately(wanted, missed, now = 9 * minute))
    assertNull(DeviceDiscovery.foundLately(wanted, missed, now = 10 * minute))
    val moved = tv.toBuilder().setAddress("http://192.0.2.21:1177/").build()
    val again = DeviceDiscovery.seenAfter(missed, listOf(moved), now = 6 * minute)
    assertEquals(listOf(moved, other), DeviceDiscovery.foundLately(wanted, again, now = 15 * minute - 1))
  }

  @Test
  fun aSavedRendererIsCheckedByTheUdnInsideTheIdCastorSavedIt() {
    val usn = "uuid:00000000-0000-4000-8000-0000000000aa::urn:schemas-upnp-org:device:MediaRenderer:1"
    assertEquals("uuid:00000000-0000-4000-8000-0000000000aa", DeviceDiscovery.rendererUdn("dlna:$usn"))
    assertEquals("uuid:00000000-0000-4000-8000-0000000000aa", DeviceDiscovery.rendererUdn(usn))
    assertNull(DeviceDiscovery.rendererUdn("dlna:http://192.0.2.21:1221/"))
    assertNull(DeviceDiscovery.rendererUdn(""))
  }

  @Test(timeout = 15_000)
  fun aClosedCastPortAndHttpRefusalsKeepTheTvOffline() = runBlocking {
    val closedPort = ServerSocket(0).use { it.localPort }
    MockWebServer().use { info ->
      info.enqueue(MockResponse().setBody("""{"ssdp_udn":"$id"}"""))
      assertNull(DeviceDiscovery.rememberedChromecast(remembered(closedPort), client(info)))
      info.enqueue(MockResponse().setResponseCode(503))
      assertNull(DeviceDiscovery.rememberedChromecast(remembered(8009), client(info)))
    }
  }

  @Test(timeout = 15_000)
  fun aRedirectIsNotFollowedAndCancellingDiscoveryCancelsTheProbe() = runBlocking {
    MockWebServer().use { info ->
      val http = client(info)
      info.enqueue(MockResponse().setResponseCode(302).setHeader("Location", info.url("/untrusted")))
      assertNull(DeviceDiscovery.rememberedChromecast(remembered(8009), http))
      assertEquals(1, info.requestCount)
      info.takeRequest()
      info.enqueue(MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE))
      val pending = async { DeviceDiscovery.rememberedChromecast(remembered(8009), http) }
      withContext(Dispatchers.IO) { assertNotNull(info.takeRequest(3, TimeUnit.SECONDS)) }
      withTimeout(1000) { pending.cancelAndJoin() }
      assertTrue(pending.isCancelled)
    }
  }

  @Test(timeout = 15_000)
  fun manualAndOtherReceiverTypesAreNotProbed() = runBlocking {
    MockWebServer().use { info ->
      val http = client(info)
      val saved = remembered(8009)
      assertNull(DeviceDiscovery.rememberedChromecast(null, http))
      assertNull(DeviceDiscovery.rememberedChromecast(saved.toBuilder().clearId().build(), http))
      assertNull(DeviceDiscovery.rememberedChromecast(saved.toBuilder().setType(DeviceType.DEVICE_TYPE_DLNA).build(), http))
      assertEquals(0, info.requestCount)
    }
  }

  // The app lists what it finds as the engine lists what its search returns (ExternalDiscovery,
  // Directory.discover, Info.Public), so a TV saved from the app's search is the TV the engine casts to.
  @Test
  fun aSearchIsListedAsTheEngineListsIt() {
    fun found(id: String, type: DeviceType, address: String = "192.168.1.65:1", name: String = "TV") =
      Device.newBuilder().setId(id).setName(name).setType(type).setAddress(address).build()
    val listed =
      DeviceDiscovery.listed(
        listOf(
          found(id, DeviceType.DEVICE_TYPE_CHROMECAST, "192.168.1.65:8009", "[LG] webOS TV OLED42C24LA"),
          found("uuid:tv::urn:schemas-upnp-org:device:MediaRenderer:1", DeviceType.DEVICE_TYPE_DLNA),
          found("roku-serial", DeviceType.DEVICE_TYPE_ROKU),
          found("fcast-id", DeviceType.DEVICE_TYPE_FCAST),
          found("AA:BB:CC:DD:EE:FF", DeviceType.DEVICE_TYPE_AIRPLAY),
          // The same id on another protocol is another device.
          found(id, DeviceType.DEVICE_TYPE_AIRPLAY),
          // Dropped: no known type, no id, no address, and an id already listed.
          found("unknown", DeviceType.DEVICE_TYPE_UNSPECIFIED),
          found("", DeviceType.DEVICE_TYPE_DLNA),
          found("no-address", DeviceType.DEVICE_TYPE_DLNA, address = ""),
          found(id, DeviceType.DEVICE_TYPE_CHROMECAST, "192.168.1.99:8009", "Later"),
        )
      )
    assertEquals(
      listOf(
        "chromecast:$id",
        "dlna:uuid:tv::urn:schemas-upnp-org:device:MediaRenderer:1",
        "roku:roku-serial",
        "fcast:fcast-id",
        "airplay:AA:BB:CC:DD:EE:FF",
        "airplay:$id",
      ),
      listed.map { it.id },
    )
    val first = listed.first()
    assertEquals("[LG] webOS TV OLED42C24LA", first.name)
    assertEquals("192.168.1.65:8009", first.address)
    assertEquals(DeviceType.DEVICE_TYPE_CHROMECAST, first.type)
  }

  private fun renderer(host: String) =
    Device.newBuilder()
      .setId("uuid:$host::urn:schemas-upnp-org:device:MediaRenderer:1")
      .setName("TV at $host")
      .setType(DeviceType.DEVICE_TYPE_DLNA)
      .setAddress("http://$host:1234/description.xml")
      .build()

  @Test(timeout = 15_000)
  fun eachAnnouncedHostIsAskedOnceExceptThoseAskedAlreadyOrTooLate() = runBlocking {
    val announced = kotlinx.coroutines.channels.Channel<String>(kotlinx.coroutines.channels.Channel.UNLIMITED)
    var clock = 0L
    val asked = java.util.Collections.synchronizedList(mutableListOf<String>())
    // The same TV announced as Chromecast and AirPlay, the saved TV, another TV, and one announced too late.
    for (host in listOf("192.0.2.10", "192.0.2.10", "192.0.2.20", "192.0.2.30")) announced.send(host)
    val late = launch {
      clock = DeviceDiscovery.ANNOUNCED_WINDOW_MS - 1_000
      announced.send("192.0.2.40")
      announced.close()
    }
    val found =
      DeviceDiscovery.askAnnounced(announced, setOf("192.0.2.20"), DeviceDiscovery.ANNOUNCED_WINDOW_MS, { clock }) {
        asked += it
        listOf(renderer(it))
      }
    late.join()
    assertEquals(listOf("192.0.2.10", "192.0.2.30"), asked.sorted())
    assertEquals(listOf("192.0.2.10", "192.0.2.30"), found.getOrThrow().map { it.name.removePrefix("TV at ") }.sorted())
  }

  @Test(timeout = 15_000)
  fun aHostThatNeverAnswersHidesNoOtherRenderer() = runBlocking {
    val announced = kotlinx.coroutines.channels.Channel<String>(kotlinx.coroutines.channels.Channel.UNLIMITED)
    announced.send("192.0.2.10")
    announced.send("192.0.2.20")
    announced.send("192.0.2.30")
    announced.close()
    val started = System.nanoTime()
    val found =
      DeviceDiscovery.askAnnounced(announced, emptySet(), 3_000, { 0L }) { host ->
        when (host) {
          "192.0.2.10" -> awaitCancellation()
          "192.0.2.20" -> throw java.net.SocketException("unreachable")
          else -> listOf(renderer(host))
        }
      }
    assertEquals(listOf("TV at 192.0.2.30"), found.getOrThrow().map { it.name })
    // The silent host is given up at the window's end, not waited on forever.
    assertTrue(TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - started) < 5_000)
  }
}
