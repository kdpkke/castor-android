package com.muratoreware.castorandroid

import android.content.Context
import android.net.ConnectivityManager
import android.net.IpPrefix
import android.net.TetheringInterface
import android.net.TetheringManager
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import android.util.Xml
import castor.v1.DeviceOuterClass.Device
import castor.v1.DeviceOuterClass.DeviceType
import java.net.DatagramPacket
import java.net.Inet4Address
import java.net.InetAddress
import java.net.MulticastSocket
import java.net.NetworkInterface
import java.net.InetSocketAddress
import java.net.Socket
import java.net.URI
import java.util.Locale
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlinx.coroutines.*
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.ReceiveChannel
import kotlinx.coroutines.channels.SendChannel
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.withLock
import org.xmlpull.v1.XmlPullParser
import okhttp3.Call
import okhttp3.Callback
import okhttp3.ConnectionPool
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import org.json.JSONObject
import com.muratoreware.castorandroid.ui.main.CastOptions
import com.muratoreware.castorandroid.ui.main.receiverHost

// Android supplies mDNS and active hotspot interfaces; no restricted netlink enumeration is needed.
class DeviceDiscovery(private val context: Context) {
  private val nsd = context.getSystemService(NsdManager::class.java)
  // Before Android 16 an app cannot ask which interfaces tether; try the soft-AP names Android and
  // OEMs use. Each is resolved by name only, never by enumerating every interface.
  private val likelyHotspotNames = listOf("ap0", "swlan0", "softap0", "wlan1")

  // The search the engine asks for: the saved TV and the host last typed are asked directly too. The engine starts
  // for a cast and looks for its TV, which the app's own search has usually just found: a device found in the last
  // ten minutes is answered with what was found then, as the engine itself trusts a device it saw that long. The
  // engine asks for every device, and so searches, once that device does not answer there.
  suspend fun find(options: CastOptions, wanted: String = ""): List<Device> {
    val now = android.os.SystemClock.elapsedRealtime()
    val lately = seen
    foundLately(wanted, lately, now)?.let { found ->
      val at = lately.first { listed(listOf(it.device)).any { device -> device.id == wanted } }.at
      android.util.Log.i(LOG_TAG, "The engine looks for $wanted, found ${(now - at) / 1000} s ago: no search")
      return found
    }
    return find(
      options.television()?.let {
        Device.newBuilder().setId(it.id).setName(it.name).setAddress(it.address).setType(it.type).build()
      },
      options.searchedHost(),
    )
  }

  // The same search run by the app itself, so that finding a TV never starts the engine. Its devices are listed
  // as the engine lists them, so a TV found here is the one the engine casts to. Android may hold back multicast
  // replies from an app without a multicast lock, so the search holds one, as the engine's service does; a device
  // without Wi-Fi has none to hold.
  suspend fun search(options: CastOptions): List<Device> {
    val lock =
      context.applicationContext
        .getSystemService(WifiManager::class.java)
        ?.createMulticastLock("castor-search")
        ?.apply { setReferenceCounted(false) }
    lock?.acquire()
    val started = android.os.SystemClock.elapsedRealtime()
    try {
      val found = listed(find(options))
      val after = android.os.SystemClock.elapsedRealtime() - started
      android.util.Log.i(
        LOG_TAG,
        "The search for TVs found ${found.size} after $after ms: " + found.joinToString { "${it.type.name.removePrefix("DEVICE_TYPE_")} ${it.name.take(60)} ${it.address}" },
      )
      return found
    } finally {
      lock?.release()
    }
  }

  // Every route is searched independently: one that fails (a cellular default route refusing
  // multicast, a hotspot that just stopped) neither hides receivers found on the others nor the
  // Chromecasts. The search fails only when nothing was found and some route failed. Every way ends by the deadline
  // itself, with what it found: a TV too slow to describe itself by then loses only its own place.
  suspend fun find(remembered: Device? = null, typed: String? = null): List<Device> = coroutineScope {
    val started = android.os.SystemClock.elapsedRealtime()
    val deadline = started + SEARCH_MS
    // Each way of searching says what it found and when, so a debug log shows which one missed a TV.
    fun <T : List<Device>> ended(way: String, result: Result<T>): Result<T> {
      val after = android.os.SystemClock.elapsedRealtime() - started
      result
        .onSuccess { android.util.Log.d(LOG_TAG, "search by $way found ${it.size} after $after ms") }
        .onFailure { android.util.Log.d(LOG_TAG, "search by $way failed after $after ms: $it") }
      return result
    }
    // Hosts mDNS announces, as each one resolves, to be asked for a DLNA renderer by unicast.
    val announced = Channel<String>(Channel.UNLIMITED)
    val cast = async { ended("Chromecast mDNS", attempt { chromecasts(announced) }) }
    val airplay = async { ended("AirPlay mDNS", attempt { airPlays(announced) }) }
    val fcast = async { ended("FCast mDNS", attempt { fCasts(announced) }) }
    launch {
      listOf(cast, airplay, fcast).awaitAll()
      announced.close()
    }
    val known = async { rememberedChromecast(remembered) }
    // Some TVs' Wi-Fi drops multicast while they answer directly: ask the saved and typed hosts too.
    val hosts = listOfNotNull(remembered?.address?.let(::receiverHost), typed?.let(::receiverHost)).distinct()
    val direct =
      async(Dispatchers.IO) { hosts.map { async { ended("asking $it", attempt { direct(it, remembered, deadline) }) } }.awaitAll() }
    // A TV found as Chromecast, AirPlay or FCast is asked for its DLNA renderer too, as soon as mDNS resolves it:
    // its Wi-Fi may drop the SSDP multicast while it answers a search sent to it alone.
    val renderers =
      async(Dispatchers.IO) {
        askAnnounced(announced, hosts.toSet(), android.os.SystemClock.elapsedRealtime() + ANNOUNCED_WINDOW_MS, {
          android.os.SystemClock.elapsedRealtime()
        }) {
          ssdpAt(InetAddress.getByName(it), deadline)
        }.let { ended("asking announced hosts", it) }
      }
    val ssdp =
      async(Dispatchers.IO) {
        // The default route can be cellular while the TV sits on this phone's hotspot, and the
        // phone
        // can share a hotspot while staying on home Wi-Fi: search the route and each hotspot.
        val routes = listOf<NetworkInterface?>(null) + hotspotInterfaces()
        routes.map { async { ended("SSDP on ${it?.name ?: "the default route"}", attempt { ssdp(it, deadline) }) } }.awaitAll()
      }
    val results = ssdp.await() + cast.await() + airplay.await() + fcast.await() + direct.await() + renderers.await()
    val found =
      (results.flatMap { it.getOrNull().orEmpty() } + listOfNotNull(known.await()))
        .distinctBy { "${it.type}:${it.id}" }
    if (found.isEmpty()) results.firstNotNullOfOrNull { it.exceptionOrNull() }?.let { throw it }
    synchronized(Companion) { seen = seenAfter(seen, found, android.os.SystemClock.elapsedRealtime()) }
    found
  }

  private suspend fun <T> attempt(search: suspend () -> T): Result<T> =
    try {
      Result.success(search())
    } catch (cancelled: CancellationException) {
      throw cancelled
    } catch (failure: Exception) {
      Result.failure(failure)
    }

  private suspend fun hotspotInterfaces(): List<NetworkInterface> {
    val names = tetheredInterfaceNames() ?: likelyHotspotNames
    return names.mapNotNull { name ->
      runCatching { NetworkInterface.getByName(name)?.takeIf { it.isUp && it.supportsMulticast() } }
        .getOrNull()
    }
  }

  // Android 16+ reports the active hotspot interfaces; null when unknown.
  private suspend fun tetheredInterfaceNames(): List<String>? {
    if (Build.VERSION.SDK_INT < 36) return null
    val manager = context.getSystemService(TetheringManager::class.java) ?: return null
    return withTimeoutOrNull(1000) {
      callbackFlow {
          val callback =
            object : TetheringManager.TetheringEventCallback {
              override fun onTetheredInterfacesChanged(interfaces: Set<TetheringInterface>) {
                trySend(interfaces.map { it.getInterface() })
              }
            }
          // Delivered on the binder thread: a busy main thread must not stall discovery.
          manager.registerTetheringEventCallback({ it.run() }, callback)
          awaitClose { manager.unregisterTetheringEventCallback(callback) }
        }
        .first()
    }
  }

  // Each receiver describes itself as soon as it answers, while the others are still listened for: a slow one has the
  // most time there is, and keeps no other waiting.
  private suspend fun ssdp(network: NetworkInterface?, deadline: Long): List<Device> = coroutineScope {
    val found = linkedMapOf<String, Deferred<Device?>>()
    MulticastSocket().use { socket ->
      // The default route can be cellular even while the TV is on this phone's hotspot.
      if (network != null) socket.networkInterface = network
      socket.soTimeout = 200
      for (target in listOf("urn:schemas-upnp-org:device:MediaRenderer:1", "roku:ecp")) {
        val message =
          "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: $target\r\n\r\n"
            .toByteArray()
        repeat(2) {
          socket.send(
            DatagramPacket(message, message.size, InetAddress.getByName("239.255.255.250"), 1900)
          )
        }
      }
      val until = android.os.SystemClock.elapsedRealtime() + 2200
      while (android.os.SystemClock.elapsedRealtime() < until) {
        currentCoroutineContext().ensureActive()
        val packet = DatagramPacket(ByteArray(8192), 8192)
        try {
          socket.receive(packet)
        } catch (_: java.net.SocketTimeoutException) {
          continue
        }
        val headers = ssdpHeaders(packet)
        val location = headers["location"].orEmpty()
        val target = headers["st"].orEmpty()
        if (!BrowserResolver.isHttp(location)) continue
        val family =
          when {
            target == "roku:ecp" -> DeviceType.DEVICE_TYPE_ROKU
            target.contains("MediaRenderer:") -> DeviceType.DEVICE_TYPE_DLNA
            else -> continue
          }
        val id = headers["usn"] ?: location
        found.getOrPut(id) { async { describe(id, location, family, deadline) } }
      }
    }
    found.values.awaitAll().filterNotNull()
  }

  private fun ssdpHeaders(packet: DatagramPacket): Map<String, String> =
    String(packet.data, 0, packet.length, Charsets.UTF_8)
      .lineSequence()
      .drop(1)
      .filter { ':' in it }
      .associate { it.substringBefore(':').trim().lowercase() to it.substringAfter(':').trim() }

  // UPnP 1.1 lets a control point ask one device by unicast; only that device's renderer counts.
  private suspend fun ssdpAt(host: InetAddress, deadline: Long): List<Device> = coroutineScope {
    val found = linkedMapOf<String, Deferred<Device?>>()
    java.net.DatagramSocket().use { socket ->
      socket.soTimeout = 200
      val literal = host.hostAddress.orEmpty().substringBefore('%').let { if (':' in it) "[$it]" else it }
      val message =
        "M-SEARCH * HTTP/1.1\r\nHOST: $literal:1900\r\nMAN: \"ssdp:discover\"\r\nST: urn:schemas-upnp-org:device:MediaRenderer:1\r\n\r\n"
          .toByteArray()
      repeat(2) { socket.send(DatagramPacket(message, message.size, host, 1900)) }
      val until = android.os.SystemClock.elapsedRealtime() + 1500
      while (android.os.SystemClock.elapsedRealtime() < until) {
        currentCoroutineContext().ensureActive()
        val packet = DatagramPacket(ByteArray(8192), 8192)
        try {
          socket.receive(packet)
        } catch (_: java.net.SocketTimeoutException) {
          continue
        }
        if (packet.address != host) continue
        val headers = ssdpHeaders(packet)
        val location = headers["location"].orEmpty()
        if (!BrowserResolver.isHttp(location) || !headers["st"].orEmpty().contains("MediaRenderer:")) continue
        if (receiverHost(location) != receiverHost(literal)) continue
        val id = headers["usn"] ?: location
        found.getOrPut(id) { async { describe(id, location, DeviceType.DEVICE_TYPE_DLNA, deadline) } }
      }
    }
    found.values.awaitAll().filterNotNull()
  }

  // A saved renderer is read again at its description URL, and kept only when its UDN is the same.
  private suspend fun savedRenderer(remembered: Device, deadline: Long): Device? {
    if (remembered.type != DeviceType.DEVICE_TYPE_DLNA || !BrowserResolver.isHttp(remembered.address)) return null
    val usn = remembered.id.removePrefix("dlna:")
    val udn = rendererUdn(remembered.id) ?: return null
    return describe(usn, remembered.address, DeviceType.DEVICE_TYPE_DLNA, deadline, udn)
  }

  // Each protocol on its own port: AirPlay and FCast by unicast DNS-SD, Cast by its setup API, DLNA by SSDP.
  private suspend fun direct(host: String, remembered: Device?, deadline: Long): List<Device> = coroutineScope {
    val address = InetAddress.getByName(host)
    val literal = address.hostAddress.orEmpty().substringBefore('%')
    listOf(
        async {
          attempt {
            UnicastMdns.ask(address, "_airplay._tcp.local").mapNotNull {
              val port = it.port.takeIf { port -> port > 0 } ?: ReceiverAnnouncements.AIRPLAY_PORT
              ReceiverAnnouncements.airPlay(it.name, it.txt, literal, port)
            }
          }
        },
        async {
          attempt {
            UnicastMdns.ask(address, "_fcast._tcp.local").map {
              ReceiverAnnouncements.fCast(it.name, literal, it.port)
            }
          }
        },
        async {
          attempt {
            listOfNotNull(
              chromecastAt(literal)?.let { if (it.name.isBlank()) it.toBuilder().setName(literal).build() else it }
            )
          }
        },
        async { attempt { ssdpAt(address, deadline) } },
        async {
          attempt {
            listOfNotNull(
              remembered?.takeIf { receiverHost(it.address) == host }?.let { savedRenderer(it, deadline) }
            )
          }
        },
      )
      .awaitAll()
      .flatMap { it.getOrNull().orEmpty() }
  }

  // What a receiver says of itself, read for DESCRIPTION_MS at most and never past the search's deadline.
  private suspend fun describe(
    id: String,
    location: String,
    family: DeviceType,
    deadline: Long,
    udn: String? = null,
  ): Device? {
    val url = location.toHttpUrlOrNull() ?: return null
    val started = android.os.SystemClock.elapsedRealtime()
    val call = describingClient.newCall(Request.Builder().url(url).build())
    call.timeout().timeout((deadline - started).coerceIn(1, DESCRIPTION_MS), TimeUnit.MILLISECONDS)
    val name =
      answer(call, { unread(location, started, it) }) { response ->
        if (response.code >= 400) throw java.io.IOException("HTTP ${response.code}")
        val bytes = com.muratoreware.castorandroid.data.Rpc.readLimited(response.body.byteStream(), 1_048_576)
        val parser = Xml.newPullParser()
        parser.setFeature(XmlPullParser.FEATURE_PROCESS_DOCDECL, false)
        parser.setInput(bytes.inputStream(), null)
        var label = ""
        var described: String? = null
        while (parser.next() != XmlPullParser.END_DOCUMENT) {
          if (parser.eventType != XmlPullParser.START_TAG) continue
          if (parser.name == "friendlyName" && label.isEmpty()) label = parser.nextText()
          else if (parser.name == "UDN" && described == null) described = parser.nextText().trim()
          if (label.isNotEmpty() && (udn == null || described != null)) break
        }
        // A reused address must not stand in for the saved renderer.
        if (udn != null && !udn.equals(described, ignoreCase = true)) null else label.ifBlank { url.host }
      } ?: return null
    return Device.newBuilder()
      .setId(id)
      .setName(name)
      .setType(family)
      .setAddress(location)
      .build()
  }

  private fun unread(location: String, started: Long, failure: Exception) {
    val after = android.os.SystemClock.elapsedRealtime() - started
    android.util.Log.d(LOG_TAG, "the description at ${receiverHost(location) ?: "?"} was not read after $after ms: $failure")
  }

  private val castAnnouncements = android.util.LruCache<String, String>(128)

  private suspend fun chromecasts(announced: SendChannel<String>? = null): List<Device> =
    services("_googlecast._tcp.", announced) { resolved, host ->
      val address = URI("http", null, host, resolved.port, null, null, null).rawAuthority
      val name = resolved.attributes["fn"]?.toString(Charsets.UTF_8) ?: resolved.serviceName
      val id = resolved.attributes["id"]?.toString(Charsets.UTF_8) ?: resolved.serviceName
      val connectivity = context.getSystemService(ConnectivityManager::class.java)
      val network = if (Build.VERSION.SDK_INT >= 34) resolved.network else null
      val links = connectivity?.getLinkProperties(network ?: connectivity.activeNetwork)
      val details =
        JSONObject()
          .put("device", name.take(120))
          .put("address", address)
          .put("interface", links?.interfaceName)
          .put("port", resolved.port)
          .put("family", if (':' in host) "IPv6" else "IPv4")
          .put("model", resolved.attributes["md"]?.toString(Charsets.UTF_8)?.take(100))
          .put("cast_version", resolved.attributes["ve"]?.toString(Charsets.UTF_8)?.take(24))
          .put("capabilities", resolved.attributes["ca"]?.toString(Charsets.UTF_8)?.toIntOrNull())
          .put("state", resolved.attributes["st"]?.toString(Charsets.UTF_8)?.toIntOrNull())
          .toString()
      if (castAnnouncements.put(id, details) != details) {
        android.util.Log.i(LOG_TAG, "chromecast announced $details")
      }
      Device.newBuilder()
        .setId(id)
        .setName(name)
        .setType(DeviceType.DEVICE_TYPE_CHROMECAST)
        .setAddress(address)
        .build()
    }

  // AirPlay receivers that play video; audio-only speakers and Macs are left out, as the engine refuses them.
  private suspend fun airPlays(announced: SendChannel<String>? = null): List<Device> =
    services("_airplay._tcp.", announced) { resolved, host ->
      val txt = resolved.attributes.mapValues { it.value?.toString(Charsets.UTF_8).orEmpty() }
      ReceiverAnnouncements.airPlay(resolved.serviceName, txt, host, resolved.port)
    }

  private suspend fun fCasts(announced: SendChannel<String>? = null): List<Device> =
    services("_fcast._tcp.", announced) { resolved, host ->
      ReceiverAnnouncements.fCast(resolved.serviceName, host, resolved.port)
    }

  // Android resolves one service at a time on older releases: every family's resolutions take turns.
  private val resolving = kotlinx.coroutines.sync.Mutex()

  @Suppress("DEPRECATION")
  private suspend fun services(
    type: String,
    announced: SendChannel<String>?,
    device: (NsdServiceInfo, String) -> Device?,
  ): List<Device> {
    val found = mutableListOf<Device>()
    val services = callbackFlow {
      val listener =
        object : NsdManager.DiscoveryListener {
          override fun onDiscoveryStarted(type: String) {}

          override fun onDiscoveryStopped(type: String) {}

          override fun onServiceFound(info: NsdServiceInfo) {
            trySend(info)
          }

          override fun onServiceLost(info: NsdServiceInfo) {}

          override fun onStartDiscoveryFailed(type: String, code: Int) {
            close(java.io.IOException("Android mDNS discovery failed ($code)"))
          }

          override fun onStopDiscoveryFailed(type: String, code: Int) {}
        }
      nsd.discoverServices(type, NsdManager.PROTOCOL_DNS_SD, listener)
      awaitClose { runCatching { nsd.stopServiceDiscovery(listener) } }
    }
    withTimeoutOrNull(4000) {
      services.collect { service ->
        val resolved =
          resolving.withLock {
            withTimeoutOrNull(700) {
              suspendCancellableCoroutine<NsdServiceInfo?> { continuation ->
                nsd.resolveService(
                  service,
                  object : NsdManager.ResolveListener {
                    override fun onResolveFailed(info: NsdServiceInfo, code: Int) {
                      if (continuation.isActive) continuation.resume(null)
                    }

                    override fun onServiceResolved(info: NsdServiceInfo) {
                      if (continuation.isActive) continuation.resume(info)
                    }
                  },
                )
              }
            }
          }
        if (resolved != null) {
          val address =
            if (Build.VERSION.SDK_INT >= 34) {
              val connectivity = context.getSystemService(ConnectivityManager::class.java)
              val links = connectivity?.getLinkProperties(resolved.network ?: connectivity.activeNetwork)
              val prefixes = links?.linkAddresses.orEmpty().map { IpPrefix(it.address, it.prefixLength) }
              preferredAddress(resolved.hostAddresses) { ip -> prefixes.any { it.contains(ip) } } ?: resolved.host
            } else {
              resolved.host
            }
          val host = address?.hostAddress ?: return@collect
          announced?.trySend(host)
          device(resolved, host)?.let { found += it }
        }
      }
    }
    return found
  }

  companion object {
    internal fun preferredAddress(addresses: List<InetAddress>, onLink: (InetAddress) -> Boolean): InetAddress? =
      addresses.minByOrNull { address ->
        when {
          address !is Inet4Address && address.isLinkLocalAddress -> 4
          onLink(address) -> if (address is Inet4Address) 0 else 1
          address is Inet4Address -> 2
          else -> 3
        }
      }

    internal const val LOG_TAG = "CastorDiscovery"

    // The engine waits 5 s for a search (its network timeout) and hears nothing of one that takes longer.
    private const val SEARCH_MS = 4_700L

    // A TV on a busy Wi-Fi or just waking can take seconds to describe itself; most answer a search within one.
    private const val DESCRIPTION_MS = 3_000L

    // Unicast searches of announced hosts end within the time a search has, which mDNS itself takes 4 s of.
    internal const val ANNOUNCED_WINDOW_MS = 4_500L

    // Asks each announced host once, skipping those asked otherwise, until the window closes: a host announced too late
    // for an answer to arrive in time is left to the multicast search. A host that does not answer only loses its own.
    internal suspend fun askAnnounced(
      announced: ReceiveChannel<String>,
      asked: Set<String>,
      deadline: Long,
      now: () -> Long,
      ask: suspend (String) -> List<Device>,
    ): Result<List<Device>> = coroutineScope {
      val seen = asked.toMutableSet()
      val asks = mutableListOf<Deferred<List<Device>>>()
      for (host in announced) {
        val left = deadline - now()
        if (left < UNICAST_ANSWER_MS || !seen.add(host)) continue
        asks +=
          async {
            try {
              withTimeoutOrNull(left) { ask(host) }.orEmpty()
            } catch (cancelled: CancellationException) {
              throw cancelled
            } catch (_: Exception) {
              emptyList()
            }
          }
      }
      Result.success(asks.awaitAll().flatten())
    }

    // A unicast search waits this long for its answer; a host announced with less time left is not asked.
    private const val UNICAST_ANSWER_MS = 1_500L

    // The devices found lately, when the one the engine looks for is among them and so stands for a new search; null
    // when a search must run.
    internal fun foundLately(wanted: String, seen: List<Seen>, now: Long): List<Device>? =
      seen
        .filter { now - it.at < FOUND_LATELY_MS }
        .map { it.device }
        .takeIf { wanted.isNotEmpty() && listed(it).any { device -> device.id == wanted } }

    // As long as the engine trusts a device it saw (its seenDeviceTTL).
    internal const val FOUND_LATELY_MS = 10 * 60_000L

    // A device and when it was last found.
    internal class Seen(val device: Device, val at: Long)

    // What the searches of this run of Castor found, the app's and the engine's, which share it. The picker searches
    // again and again and keeps a TV one search missed: so must this, or a cast to that TV would search for it anew.
    @Volatile private var seen: List<Seen> = emptyList()

    internal fun seenAfter(seen: List<Seen>, found: List<Device>, now: Long): List<Seen> =
      found.map { Seen(it, now) } +
        seen.filter { old ->
          now - old.at < FOUND_LATELY_MS && found.none { it.type == old.device.type && it.id == old.device.id }
        }

    // What a search found as the engine lists it (its ExternalDiscovery, Directory.discover and Info.Public): a
    // device of a type the engine casts to, with an id and an address; its id is the type's name, a colon and the
    // id the search found; each id once, the first kept.
    internal fun listed(found: List<Device>): List<Device> =
      found
        .mapNotNull { device ->
          val type = engineTypes[device.type] ?: return@mapNotNull null
          if (device.id.isEmpty() || device.address.isEmpty()) return@mapNotNull null
          Device.newBuilder()
            .setId("$type:${device.id}")
            .setName(device.name)
            .setType(device.type)
            .setAddress(device.address)
            .build()
        }
        .distinctBy { it.id }

    // The engine's name for each type it casts to: the contract's name, lower case, without its prefix.
    private val engineTypes =
      listOf(
          DeviceType.DEVICE_TYPE_DLNA,
          DeviceType.DEVICE_TYPE_CHROMECAST,
          DeviceType.DEVICE_TYPE_ROKU,
          DeviceType.DEVICE_TYPE_FCAST,
          DeviceType.DEVICE_TYPE_AIRPLAY,
        )
        .associateWith { it.name.removePrefix("DEVICE_TYPE_").lowercase(Locale.ROOT) }

    // A saved renderer's id is the engine's "dlna:" before the USN the TV announced.
    internal fun rendererUdn(id: String): String? =
      id.removePrefix("dlna:").substringBefore("::").takeIf { it.startsWith("uuid:") }

    internal val knownClient =
      OkHttpClient.Builder()
        .callTimeout(3, TimeUnit.SECONDS)
        .connectTimeout(1, TimeUnit.SECONDS)
        .readTimeout(2500, TimeUnit.MILLISECONDS)
        .followRedirects(false)
        .followSslRedirects(false)
        .retryOnConnectionFailure(false)
        // No connection is kept for the next search: the TV may have closed it by then, and nothing is retried.
        .connectionPool(ConnectionPool(0, 1, TimeUnit.SECONDS))
        .build()

    // Each call sets how long it may take in all, which alone limits it.
    private val describingClient =
      knownClient.newBuilder()
        .connectTimeout(DESCRIPTION_MS, TimeUnit.MILLISECONDS)
        .readTimeout(DESCRIPTION_MS, TimeUnit.MILLISECONDS)
        .build()

    // What read makes of a call's response; null, once failed has heard why, when the call or read fails. The call ends
    // with the coroutine that waits for it, and then nobody is told.
    private suspend fun <T : Any> answer(call: Call, failed: (Exception) -> Unit = {}, read: (Response) -> T?): T? =
      suspendCancellableCoroutine { continuation ->
        continuation.invokeOnCancellation { call.cancel() }
        fun fail(error: Exception) {
          if (!continuation.isActive) return
          failed(error)
          continuation.resume(null)
        }
        call.enqueue(
          object : Callback {
            override fun onFailure(call: Call, e: java.io.IOException) = fail(e)

            override fun onResponse(call: Call, response: Response) {
              val found =
                try {
                  response.use(read)
                } catch (error: Exception) {
                  return fail(error)
                }
              if (continuation.isActive) continuation.resume(found)
            }
          }
        )
      }

    internal suspend fun rememberedChromecast(
      remembered: Device?,
      client: OkHttpClient = knownClient,
    ): Device? {
      if (remembered == null || remembered.type != DeviceType.DEVICE_TYPE_CHROMECAST) return null
      val rawId = remembered.id.removePrefix("chromecast:")
      val expected = castIdentity(rawId) ?: return null
      val address = runCatching {
        URI(if ("://" in remembered.address) remembered.address else "http://${remembered.address}")
      }.getOrNull() ?: return null
      val host = address.host ?: return null
      if (
        address.scheme != "http" || address.userInfo != null || address.rawQuery != null ||
          address.fragment != null || address.path !in listOf("", "/") || address.port !in 1..65535
      ) return null
      // A reused IP or friendly name is not evidence of the saved receiver's identity.
      val found = chromecastAt(host, address.port, client)?.takeIf { it.id == expected } ?: return null
      return remembered.toBuilder()
        .setId(rawId)
        .setName(found.name.ifBlank { remembered.name })
        .build()
    }

    // The Chromecast at host as its setup API names it, once its Cast port answers; blank name if unnamed.
    internal suspend fun chromecastAt(
      host: String,
      port: Int = 8009,
      client: OkHttpClient = knownClient,
    ): Device? {
      val call = runCatching {
        val endpoint = URI("http", null, host, 8008, "/setup/eureka_info", null, null).toASCIIString()
        client.newCall(Request.Builder().url(endpoint).header("Accept", "application/json").build())
      }.getOrNull() ?: return null
      return answer(call) { response ->
        if (!response.isSuccessful) return@answer null
        // The bounded reader rejects oversized descriptions before JSON parsing.
        val bytes = com.muratoreware.castorandroid.data.Rpc.readLimited(response.body.byteStream(), 65_536)
        val info = JSONObject(bytes.toString(Charsets.UTF_8))
        val id = castIdentity(info.optString("ssdp_udn")) ?: return@answer null
        Socket().use { socket -> socket.connect(InetSocketAddress(host, port), 500) }
        Device.newBuilder()
          .setId(id)
          .setName(info.optString("name"))
          .setType(DeviceType.DEVICE_TYPE_CHROMECAST)
          .setAddress(URI("http", null, host, port, null, null, null).rawAuthority)
          .build()
      }
    }

    private fun castIdentity(value: String): String? =
      value.removePrefix("uuid:").replace("-", "").lowercase(Locale.ROOT)
        .takeIf { it.matches(Regex("[0-9a-f]{32}")) }
  }
}
