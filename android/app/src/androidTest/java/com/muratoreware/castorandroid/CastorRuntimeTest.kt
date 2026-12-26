package com.muratoreware.castorandroid

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.os.IBinder
import androidx.lifecycle.ViewModelProvider
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import castor.scraping.v1.Scraping.ResolveRequest
import castor.v1.CastOuterClass.*
import castor.v1.DeviceOuterClass.DeviceType
import castor.v1.DeviceOuterClass.Target
import castor.v1.StreamOuterClass.Stream
import com.muratoreware.castorandroid.data.DataRepository
import com.muratoreware.castorandroid.data.Rpc
import com.muratoreware.castorandroid.ui.main.AppLanguage
import com.muratoreware.castorandroid.ui.main.CastOptions
import com.muratoreware.castorandroid.ui.main.CastPhase
import com.muratoreware.castorandroid.ui.main.MainScreenViewModel
import com.muratoreware.castorandroid.ui.main.WatchedVideo
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.first
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okio.Buffer
import org.junit.Assert.*
import org.junit.Test

class CastorRuntimeTest {
  private val instrumentation = InstrumentationRegistry.getInstrumentation()
  private val context = instrumentation.targetContext

  @Test
  fun platformBridgeAuthenticatesEmptyDiscoveryRequests() = runBlocking {
    val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
    var calls = 0
    val device =
      castor.v1.DeviceOuterClass.Device.newBuilder()
        .setId("fixture")
        .setName("Fixture TV")
        .setType(DeviceType.DEVICE_TYPE_DLNA)
        .setAddress("http://127.0.0.1/description.xml")
        .build()
    val bridge =
      BrowserServer(
        browser,
        {
          calls++
          listOf(device)
        },
        "fixture-token",
      )
    try {
      val devices = DataRepository(Rpc(bridge.url, "fixture-token")).devices()
      assertEquals(listOf(device), devices)
      try {
        DataRepository(Rpc(bridge.url, "wrong-token")).devices()
        fail("An unauthorized native request succeeded")
      } catch (_: java.io.IOException) {}
      assertEquals(1, calls)
      try {
        val api = Rpc(bridge.url, "fixture-token")
        api.result { api.scraping.resolve(ResolveRequest.getDefaultInstance()) }
        fail("An empty page request was accepted")
      } catch (error: java.io.IOException) {
        assertTrue(error.message.orEmpty().contains("invalid_argument"))
      }
    } finally {
      bridge.close()
      withContext(Dispatchers.Main) { browser.close() }
    }
  }

  @Test
  fun nativeTextAndHdrFiltersEncodeAFrame() {
    val command =
      ProcessBuilder(
        "${context.applicationInfo.nativeLibraryDir}/libffmpeg.so",
        "-hide_banner",
        "-f",
        "lavfi",
        "-i",
        "testsrc2=size=256x144:rate=25:duration=0.1",
        "-vf",
        "setparams=range=limited:color_primaries=bt2020:color_trc=smpte2084:colorspace=bt2020nc,zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p,drawtext=fontfile=/system/fonts/Roboto-Regular.ttf:text=Castor",
        "-frames:v",
        "1",
        "-c:v",
        "libx264",
        "-f",
        "null",
        "-",
      )
    command.environment()["LD_LIBRARY_PATH"] = context.applicationInfo.nativeLibraryDir
    val process = command.redirectErrorStream(true).start()
    val log = process.inputStream.bufferedReader().readText()
    assertEquals(log, 0, process.waitFor())
  }

  @Test fun phoneEngineTranscodesForADlnaReceiverAndStops() = castFixture(false)

  @Test
  fun phoneVideoRestartsOnTheSameTVWithoutLosingItsPrivateFileRoute() =
    castFixture(false, local = true, restart = true)

  @Test
  fun aLiveReceiverStalledAtOneSecondRestartsWithoutTheScreen() =
    castFixture(true, renewing = true, stalledLive = true)

  @Test fun pageWithPixelWrappedHlsIsAdmittedAndCasts() = castFixture(true)

  @Test
  fun livePageRenewsExpiredPlaylistWhileThePhoneKeepsServing() = castFixture(true, renewing = true)

  @Test
  fun playerPreparedLivePlaylistCastsAndRenewsThroughTheOriginalPage() =
    castFixture(true, renewing = true, playerPrepared = true)

  @Test
  fun failedPlaylistRenewalIsAnErrorInsteadOfCompletion() =
    castFixture(true, renewing = true, denyRenewal = true)

  @Test
  fun nativeQualityKeeps1440pInsteadOfInheritingThe1080pDefault() =
    castFixture(false, nativeQuality = true)

  @Test
  @androidx.test.filters.SdkSuppress(minSdkVersion = 29)
  fun nativePhoneVideoKeepsItsByteRangesAcrossActivityRecreation() =
    castFixture(false, local = true, quality = "native")

  @Test
  fun extensionlessDownloadStartsCastingBeforeTheOriginFinishes() =
    castFixture(false, download = true)

  @Test
  fun aReceiverWithoutPauseIsStoppedWhereItPlaysAndResumedFromThere() =
    castFixture(false, pauseless = true)

  // A Samsung UE50RU7170 refused Pause with UPnP 701 while an original file played on. This receiver does so unless the
  // file's response says that its bytes can be sought, which is what Jellyfin's Samsungs needed.
  @Test
  fun anOriginalFileIsServedSoThatASamsungPausesIt() = castFixture(false, quality = "native", samsung = true)

  // The same television refused it for a stream castor makes, whose bytes cannot be sought but whose time can.
  @Test
  fun aConvertedStreamIsServedSoThatASamsungPausesIt() = castFixture(false, samsung = true)

  // It also asks, before it plays, whether the stream can be asked for from a position. Told so, it makes the viewer's
  // seek itself, on the stream it has: castor cutting that stream had the TV show an error of the network.
  @Test
  fun aConvertedStreamIsSoughtByTheSamsungItself() = castFixture(false, samsung = true, seeks = true)

  // The cast of a file whose subtitles only the file carries: changing its settings had the receiver handed a stream made
  // from where it was, without them.
  @Test
  fun anOriginalFileRestartedFurtherInIsTheSameFileSoughtByTheReceiver() =
    castFixture(false, quality = "native", samsung = true, resumes = true)

  @Test
  fun aReceiverSlowToLoadWhereTheViewerMovedItKeepsItsFile() =
    castFixture(false, quality = "native", samsung = true, resumes = true, loadsFor = 12_500)

  @Test
  fun aSamsungThatRefusesTheSeekIsStoppedBeforeItIsHandedTheStreamFromThere() =
    castFixture(false, samsung = true, seeks = false)

  @Test
  fun aReceiverThatWillNotPauseWhatItPlaysIsStoppedAndResumedFromThere() =
    castFixture(false, pauseless = true, samsung = true)

  // The Gigaset's seeks of ten seconds each took six: every one read the source again. Within what the read holds,
  // the engine makes the speaker's stream again from there and hands it over at once.
  @Test
  fun aSpeakerMovedWithinWhatTheReadHoldsIsHandedTheStreamFromThereAtOnce() =
    castFixture(false, speaker = true)

  private suspend fun movesWithinItsFile(
    loadsFor: Long,
    data: DataRepository,
    id: String,
    loads: java.util.concurrent.atomic.AtomicInteger,
    target: java.util.concurrent.atomic.AtomicLong,
    source: String,
    uri: () -> String,
  ) =
    if (loadsFor > 0) seeksWithoutStartingAnew(data, id, loads, target, uri)
    else restartsOnTheSameFile(data, id, loads, target, source, uri)

  private suspend fun restartsOnTheSameFile(
    data: DataRepository,
    id: String,
    loads: java.util.concurrent.atomic.AtomicInteger,
    target: java.util.concurrent.atomic.AtomicLong,
    source: String,
    uri: () -> String,
  ) = kotlinx.coroutines.coroutineScope {
    withTimeout(20_000) { while ((data.playback(id).positionMs ?: 0) < 8_000) delay(100) }
    // The service keeps where the video is, for the next time it is cast.
    val video = WatchedVideo.digest(source)
    fun kept() = CastOptions(context).watched()?.takeIf { it.digest == video }?.positionMs ?: -1
    assertTrue("Kept at ${kept()} ms", kept() >= 3_000)
    // A receiver handed the file again is at its beginning for a moment: that is not where the viewer was.
    val least = java.util.concurrent.atomic.AtomicLong(kept())
    val keeping = launch(Dispatchers.IO) {
      while (true) {
        least.accumulateAndGet(kept(), Math::min)
        delay(20)
      }
    }
    val loaded = loads.get()
    assertTrue("The receiver plays the file itself: ${uri()}", uri().endsWith("/source.mp4"))
    data.restart(id)
    withTimeout(30_000) { while (loads.get() == loaded || target.get() < 0) delay(50) }
    assertTrue("The receiver is handed the same file, not a stream made from there: ${uri()}", uri().endsWith("/source.mp4"))
    assertEquals("It is handed once", loaded + 1, loads.get())
    assertTrue("It is sent back where it was: ${target.get()} s", target.get() in 4..15)
    withTimeout(15_000) { while ((data.playback(id).positionMs ?: 0) < target.get() * 1000 + 3_000) delay(100) }
    keeping.cancel()
    assertTrue("The restart lost where the video was: ${least.get()} ms", least.get() >= 3_000)
  }

  // A receiver that takes longer than ten seconds to load, as a Samsung on a slow Wi-Fi: it is waited for, keeps the
  // file it has, and is sought once more only when it is ready.
  private suspend fun seeksWithoutStartingAnew(
    data: DataRepository,
    id: String,
    loads: java.util.concurrent.atomic.AtomicInteger,
    target: java.util.concurrent.atomic.AtomicLong,
    uri: () -> String,
  ) {
    withTimeout(15_000) { while ((data.playback(id).positionMs ?: 0) < 1_000) delay(100) }
    val loaded = loads.get()
    val played = uri()
    val asked = android.os.SystemClock.elapsedRealtime()
    data.seek(id, 10_000)
    val took = android.os.SystemClock.elapsedRealtime() - asked
    assertTrue("The seek is waited for: $took ms", took >= 12_000)
    assertEquals(10L, target.get())
    assertEquals("The receiver keeps the file it plays", loaded, loads.get())
    assertEquals(played, uri())
    withTimeout(15_000) { while ((data.playback(id).positionMs ?: 0) < 12_000) delay(100) }
  }

  // The video cast last, cast again after it was stopped: the same file, taken up where it was left.
  private suspend fun beginsWhereItWasLeft(
    loadsFor: Long,
    data: DataRepository,
    receiver: Target,
    source: String,
    loads: java.util.concurrent.atomic.AtomicInteger,
    target: java.util.concurrent.atomic.AtomicLong,
    uri: () -> String,
  ) {
    val loaded = loads.get()
    target.set(-1)
    val id =
      data.cast(
        MainScreenViewModel.request(source, false, receiver, "native")
          .toBuilder()
          .setStart(com.google.protobuf.Duration.newBuilder().setSeconds(15))
          .build()
      )
    withTimeout(30_000 + loadsFor) { while (loads.get() == loaded || target.get() < 0) delay(50) }
    assertTrue("The receiver is handed the file itself: ${uri()}", uri().endsWith("/source.mp4"))
    assertEquals("It is handed once", loaded + 1, loads.get())
    assertEquals("It begins where it was left", 15L, target.get())
    withTimeout(15_000 + loadsFor) { while ((data.playback(id).positionMs ?: 0) < 17_000) delay(100) }
    assertEquals("It is not handed anything else", loaded + 1, loads.get())
    data.stop(id)
  }

  private fun castFixture(
    pixels: Boolean,
    nativeQuality: Boolean = false,
    renewing: Boolean = false,
    denyRenewal: Boolean = false,
    local: Boolean = false,
    download: Boolean = false,
    restart: Boolean = false,
    stalledLive: Boolean = false,
    playerPrepared: Boolean = false,
    quality: String = "90",
    pauseless: Boolean = false,
    speaker: Boolean = false,
    samsung: Boolean = false,
    // Whether the receiver makes the viewer's seek itself; null for a cast that is not sought.
    seeks: Boolean? = null,
    resumes: Boolean = false,
    // How long the receiver loads before it answers a seek, refusing any other meanwhile.
    loadsFor: Long = 0,
  ) = runBlocking {
    grantPermissions()
    ActivityScenario.launch(MainActivity::class.java).use { activity ->
      val bound = CompletableDeferred<CastorService>()
      val connection =
        object : ServiceConnection {
          override fun onServiceConnected(name: ComponentName, binder: IBinder) {
            bound.complete((binder as CastorService.LocalBinder).service)
          }

          override fun onServiceDisconnected(name: ComponentName) {}
        }
      context.bindService(
        Intent(context, CastorService::class.java),
        connection,
        Context.BIND_AUTO_CREATE,
      )
      try {
        val service = withTimeout(10_000) { bound.await() }
        val api =
          withTimeout(60_000) {
            while (service.endpoint.value == null) {
              service.failure.value?.let { error(it) }
              delay(100)
            }
            service.endpoint.value!!
          }
        val sample =
          File.createTempFile(
            "castor-fixture",
            if (pixels) ".ts" else if (download) ".mkv" else ".mp4",
            context.cacheDir,
          )
        val duration =
          if (download) 240
          else if (renewing) 4 else if (pixels) 60 else if (nativeQuality) 12 else 30
        val command =
          listOf(
            "${context.applicationInfo.nativeLibraryDir}/libffmpeg.so",
            "-y",
            "-hide_banner",
            "-f",
            "lavfi",
            "-i",
            when {
              nativeQuality -> "testsrc2=size=256x1440:rate=2"
              playerPrepared || stalledLive -> "testsrc2=size=320x192:rate=25"
              else -> "testsrc2=size=320x180:rate=25"
            },
            "-f",
            "lavfi",
            "-i",
            "sine=frequency=1000:sample_rate=48000",
            "-t",
            duration.toString(),
            "-c:v",
            "libx264",
            "-profile:v",
            "main",
            "-pix_fmt",
            "yuv420p",
            "-c:a",
            "aac",
          ) +
            (if (pixels) listOf("-f", "mpegts")
            else if (download) listOf("-f", "matroska") else listOf("-movflags", "+faststart")) +
            sample.path
        val encoder =
          ProcessBuilder(command)
            .apply { environment()["LD_LIBRARY_PATH"] = context.applicationInfo.nativeLibraryDir }
            .redirectErrorStream(true)
            .start()
        val log = encoder.inputStream.bufferedReader().readText()
        assertEquals(log, 0, encoder.waitFor())
        assertTrue(sample.length() > 0)
        val selected =
          if (local) videoFixture(context, "Phone video.mp4", sample.readBytes()) else null
        val originStarted = java.util.concurrent.atomic.AtomicLong()
        val wrapped = if (pixels) pixelSegment(sample.readBytes()) else null
        val nativeMedia = java.io.ByteArrayOutputStream()
        val received = CountDownLatch(1)
        val confirmed = CountDownLatch(1)
        val continued = CountDownLatch(1)
        val receivedBytes = java.util.concurrent.atomic.AtomicLong()
        val fetches = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val server = MockWebServer()
        var uri = ""
        val tickets = java.util.concurrent.atomic.AtomicInteger()
        val playerPages = java.util.concurrent.atomic.AtomicInteger()
        val playerFixture =
          if (playerPrepared)
            instrumentation.context.assets.open("player.html").bufferedReader().use {
              it.readText()
            }
          else ""
        val issued = java.util.concurrent.atomic.AtomicLong()
        val blocked = java.util.concurrent.atomic.AtomicBoolean()
        val began = android.os.SystemClock.elapsedRealtime()
        // Like a real renderer, the fixture stops once it read the whole stream and played it out;
        // a live stream that ended leaves it only the few seconds near the live edge.
        val playing = java.util.concurrent.atomic.AtomicLong()
        val plays = java.util.concurrent.atomic.AtomicInteger()
        val loads = java.util.concurrent.atomic.AtomicInteger()
        val pauses = java.util.concurrent.atomic.AtomicInteger()
        val stops = java.util.concurrent.atomic.AtomicInteger()
        // How many streams the receiver had been handed when it was last stopped.
        val stoppedAt = java.util.concurrent.atomic.AtomicInteger()
        val originReads = java.util.concurrent.atomic.AtomicInteger()
        val exhausted = java.util.concurrent.atomic.AtomicBoolean()
        // Where the receiver was last told to seek, in seconds.
        val target = java.util.concurrent.atomic.AtomicLong(-1)
        val loading = java.util.concurrent.atomic.AtomicBoolean()
        val paused = java.util.concurrent.atomic.AtomicBoolean()
        // What the stream's response says of it, by which a Samsung decides whether it pauses.
        val features = java.util.concurrent.atomic.AtomicReference("")
        val seekable = if (quality == "native") "DLNA.ORG_OP=01" else "DLNA.ORG_OP=10"
        // What the receiver was told before it played of the positions it may ask for, and what it asked for since.
        val offered = java.util.concurrent.atomic.AtomicReference("")
        val answered = java.util.concurrent.atomic.AtomicReference("")
        val sought = java.util.concurrent.CopyOnWriteArrayList<String>()
        // The fetch whose bytes the receiver plays: one it left for another position ends unheard.
        val fetch = java.util.concurrent.atomic.AtomicInteger()
        fun playedOut() =
          exhausted.get() &&
            (renewing ||
              android.os.SystemClock.elapsedRealtime() - playing.get() >= duration * 1000L)
        server.dispatcher =
          object : Dispatcher() {
            private fun fetch(npt: String?) {
              val own = fetch.incrementAndGet()
              fetches.launch {
                if (seeks != null && npt == null) {
                  val question = URL(uri).openConnection() as HttpURLConnection
                  question.requestMethod = "HEAD"
                  question.setRequestProperty("TimeSeekRange.dlna.org", "npt=0-")
                  offered.set(question.getHeaderField("TimeSeekRange.dlna.org").orEmpty())
                  question.disconnect()
                }
                if (npt != null) sought.add(npt)
                val response = URL(uri).openConnection() as HttpURLConnection
                response.connectTimeout = 15_000
                response.readTimeout = 30_000
                if (npt != null) response.setRequestProperty("TimeSeekRange.dlna.org", npt)
                if (samsung) response.setRequestProperty("getcontentFeatures.dlna.org", "1")
                try {
                  response.inputStream.use { input ->
                    if (npt != null) answered.set(response.getHeaderField("TimeSeekRange.dlna.org").orEmpty())
                    features.set(response.getHeaderField("contentFeatures.dlna.org").orEmpty())
                    val buffer = ByteArray(4096)
                    while (own == fetch.get()) {
                      val count = input.read(buffer)
                      if (count < 0) {
                        if (own == fetch.get()) exhausted.set(true)
                        break
                      }
                      receivedBytes.addAndGet(count.toLong())
                      if (nativeQuality)
                        synchronized(nativeMedia) {
                          if (nativeMedia.size() < 2 * 1024 * 1024)
                            nativeMedia.write(buffer, 0, count)
                        }
                      if (confirmed.count == 0L) continued.countDown()
                      received.countDown()
                      if (pixels && !stalledLive && confirmed.count > 0L) {
                        check(confirmed.await(20, TimeUnit.SECONDS)) {
                          "Playback was not confirmed after the missing Play acknowledgement"
                        }
                      }
                      delay(20)
                    }
                  }
                } catch (error: java.io.IOException) {
                  // Restart deliberately closes the old chunked response before the new
                  // LOAD. A real receiver reconnects; the synthetic reader must not crash
                  // instrumentation while the replacement is being verified below.
                  if (
                    !restart &&
                      !stalledLive &&
                      !pauseless &&
                      !speaker &&
                      seeks == null &&
                      currentCoroutineContext().isActive
                  )
                    throw error
                } finally {
                  response.disconnect()
                }
              }
            }

            override fun dispatch(request: RecordedRequest): MockResponse {
              if (playerPrepared) {
                when (request.requestUrl!!.encodedPath) {
                  "/watch" ->
                    return MockResponse()
                      .setHeader("Content-Type", "text/html")
                      .setBody("<iframe src='/player'></iframe>")
                  "/player" -> {
                    playerPages.incrementAndGet()
                    return MockResponse()
                      .setHeader("Content-Type", "text/html")
                      .setBody(playerFixture)
                  }
                  "/access" -> {
                    val ticket = tickets.incrementAndGet()
                    issued.set(android.os.SystemClock.elapsedRealtime())
                    return MockResponse()
                      .setHeader("Content-Type", "application/json")
                      .setBody("{\"token\":$ticket}")
                  }
                }
                if (request.requestUrl!!.encodedPath.startsWith("/segments/"))
                  return MockResponse()
                    .setHeader("Content-Type", "image/png")
                    .setBody(Buffer().write(wrapped!!))
              }
              if (renewing && request.path == "/watch") {
                val ticket = tickets.incrementAndGet()
                issued.set(android.os.SystemClock.elapsedRealtime())
                return MockResponse()
                  .setHeader("Content-Type", "text/html")
                  .setBody("<script>fetch('/video.m3u8?ticket=$ticket');</script>")
              }
              if (
                renewing &&
                  request.requestUrl!!.encodedPath ==
                    if (playerPrepared) "/manifest" else "/video.m3u8"
              ) {
                if (
                  blocked.get() ||
                    request.requestUrl!!.queryParameter(
                      if (playerPrepared) "access" else "ticket"
                    ) != tickets.get().toString() ||
                    android.os.SystemClock.elapsedRealtime() - issued.get() >= 8000
                )
                  return MockResponse().setResponseCode(403)
                val first = (android.os.SystemClock.elapsedRealtime() - began) / 4000
                return MockResponse()
                  .setHeader("Content-Type", "application/vnd.apple.mpegurl")
                  .setBody(
                    "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:$first\n" +
                      (first..first + 2).joinToString("") {
                        "#EXT-X-DISCONTINUITY\n#EXTINF:4,\n${if (playerPrepared) "opaque-reference" else "segment.png"}?n=$it\n"
                      }
                  )
              }
              if (renewing && request.requestUrl!!.encodedPath == "/segment.png")
                return MockResponse()
                  .setHeader("Content-Type", "image/png")
                  .setBody(Buffer().write(wrapped!!))
              if (pixels && request.path == "/watch")
                return MockResponse()
                  .setHeader("Content-Type", "text/html")
                  .setBody("<video src='/video.m3u8'></video>")
              if (pixels && request.path == "/video.m3u8")
                return MockResponse()
                  .setHeader("Content-Type", "application/vnd.apple.mpegurl")
                  .setBody(
                    "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:$duration\n#EXTINF:$duration,\nsegment.png\n#EXT-X-ENDLIST\n"
                  )
              if (pixels && request.path == "/segment.png")
                return MockResponse()
                  .setHeader("Content-Type", "image/png")
                  .setBody(Buffer().write(wrapped!!))
              if (request.path == "/video.mp4" || request.path == "/download") {
                if (request.method != "HEAD") originReads.incrementAndGet()
                val bytes = sample.readBytes()
                val start =
                  request
                    .getHeader("Range")
                    ?.substringAfter("bytes=")
                    ?.substringBefore('-')
                    ?.toIntOrNull() ?: 0
                if (download && request.method != "HEAD" && start == 0)
                  originStarted.compareAndSet(0, android.os.SystemClock.elapsedRealtime())
                return MockResponse()
                  .setHeader(
                    "Content-Type",
                    if (download) "application/octet-stream" else "video/mp4",
                  )
                  .apply {
                    if (download) {
                      setHeader("Content-Disposition", "attachment; filename=movie.mkv")
                      throttleBody(4096, 50, TimeUnit.MILLISECONDS)
                    }
                  }
                  .setHeader("Accept-Ranges", "bytes")
                  .setResponseCode(if (request.getHeader("Range") != null) 206 else 200)
                  .apply {
                    if (request.getHeader("Range") != null)
                      setHeader("Content-Range", "bytes $start-${bytes.lastIndex}/${bytes.size}")
                  }
                  .setBody(Buffer().write(bytes, start, bytes.size - start))
              }
              if (request.path == "/description.xml")
                return xml(
                  if (samsung)
                    description.replace(
                      "</friendlyName>",
                      "</friendlyName><manufacturer>Samsung Electronics</manufacturer>",
                    )
                  else description
                )
              val soap = request.getHeader("SOAPAction").orEmpty().trim('"')
              val action = soap.substringAfter('#')
              val type = soap.substringBefore('#')
              val body =
                when (action) {
                  "GetProtocolInfo" ->
                    // A speaker such as the Gigaset L800HX lists sound alone.
                    if (speaker)
                      "<Source/><Sink>http-get:*:audio/mpeg:*,http-get:*:audio/wav:*,http-get:*:audio/x-aac:DLNA.ORG_PN=AAC_ADTS,http-get:*:audio/mp4:*</Sink>"
                    else
                      "<Source/><Sink>http-get:*:video/mp2t:DLNA.ORG_PN=AVC_TS_HD_50_AC3_ISO,http-get:*:video/mp4:DLNA.ORG_PN=AVC_MP4_MP_HD_AAC</Sink>"
                  "SetAVTransportURI" -> {
                    loads.incrementAndGet()
                    uri =
                      Regex("<CurrentURI>(.*?)</CurrentURI>")
                        .find(request.body.readUtf8())!!
                        .groupValues[1]
                        .replace("&amp;", "&")
                    ""
                  }
                  "Play" -> {
                    plays.incrementAndGet()
                    // Play on a paused receiver goes on with what it holds, with no new request.
                    if (paused.getAndSet(false)) return xml("""<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:PlayResponse xmlns:u="$type"/></s:Body></s:Envelope>""")
                    if (stalledLive) confirmed.countDown()
                    playing.set(android.os.SystemClock.elapsedRealtime())
                    fetch(null)
                    ""
                  }
                  "GetTransportInfo" ->
                    "<CurrentTransportState>${if (loading.get()) "TRANSITIONING" else if (paused.get()) "PAUSED_PLAYBACK" else if (playedOut()) "STOPPED" else "PLAYING"}</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>"
                  "GetPositionInfo" -> {
                    val seconds =
                      if (stalledLive) 1L
                      else
                        ((android.os.SystemClock.elapsedRealtime() - playing.get()) / 1000)
                          .coerceAtLeast(0)
                    val position = "00:%02d:%02d".format(seconds / 60, seconds % 60)
                    "<Track>1</Track><TrackDuration>00:00:30</TrackDuration><TrackMetaData/><TrackURI>${uri.replace("&", "&amp;")}</TrackURI><RelTime>$position</RelTime><AbsTime>$position</AbsTime><RelCount>0</RelCount><AbsCount>0</AbsCount>"
                  }
                  "GetMediaInfo" -> {
                    confirmed.countDown()
                    "<CurrentURI>${uri.replace("&", "&amp;")}</CurrentURI>"
                  }
                  "Stop" -> {
                    stops.incrementAndGet()
                    stoppedAt.set(loads.get())
                    ""
                  }
                  "Seek" -> {
                    val asked = Regex("<Target>(\\d+):(\\d+):(\\d+)</Target>").find(request.body.readUtf8())!!
                    val (hours, minutes, seconds) = asked.groupValues.drop(1).map { it.toLong() }
                    if (seeks != true && !resumes || loadsFor > 0 && !loading.compareAndSet(false, true))
                      return xml(
                          """<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>701</errorCode><errorDescription>Transition not available</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>"""
                        )
                        .setResponseCode(500)
                    val at = hours * 3600 + minutes * 60 + seconds
                    playing.set(android.os.SystemClock.elapsedRealtime() - at * 1000)
                    exhausted.set(false)
                    target.set(at)
                    // A file is sought by its bytes, a stream castor makes by its time.
                    fetch(if (resumes) null else "npt=$at.000-")
                    if (loadsFor > 0) {
                      Thread.sleep(loadsFor)
                      loading.set(false)
                    }
                    ""
                  }
                  "Pause" -> {
                    pauses.incrementAndGet()
                    // Gigaset's speakers have no Pause: they answer it with UPnP 401, every time.
                    val refusal =
                      when {
                        samsung && (pauseless || seekable !in features.get()) -> 701 to "Transition not available"
                        pauseless -> 401 to "Invalid Action"
                        else -> null
                      }
                    if (refusal != null)
                      return xml(
                          """<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>${refusal.first}</errorCode><errorDescription>${refusal.second}</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>"""
                        )
                        .setResponseCode(500)
                    paused.set(true)
                    ""
                  }
                  else -> return MockResponse().setResponseCode(500)
                }
              return xml(
                  """<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:${action}Response xmlns:u="$type">$body</u:${action}Response></s:Body></s:Envelope>"""
                )
                .apply {
                  // The receiver is already reading, but its Play acknowledgement misses the
                  // deadline.
                  if (pixels && !stalledLive && action == "Play")
                    setHeadersDelay(15, TimeUnit.SECONDS)
                }
            }
          }
        server.start()
        try {
          val data = DataRepository(api)
          val request =
            CastRequest.newBuilder()
              .setTarget(
                Target.newBuilder()
                  .setPinned(
                    Target.Pinned.newBuilder()
                      .setType(DeviceType.DEVICE_TYPE_DLNA)
                      .setAddress(server.url("/description.xml").toString())
                  )
              )
              .setSource(
                Source.newBuilder().apply {
                  if (pixels)
                    setPages(Source.Pages.newBuilder().addUrls(server.url("/watch").toString()))
                  else setStream(Stream.newBuilder().setUrl(server.url("/video.mp4").toString()))
                }
              )
              .setPreferences(
                Preferences.newBuilder().setMaxHeight(if (playerPrepared || stalledLive) 192 else 90)
              )
              .build()
          val chosenRequest =
            if (nativeQuality)
              com.muratoreware.castorandroid.ui.main.MainScreenViewModel.request(
                server.url("/video.mp4").toString(),
                false,
                request.target,
                "native",
              )
            else request
          var model: MainScreenViewModel? = null
          val id =
            if (!pixels && !nativeQuality && !pauseless && !speaker) {
              activity.onActivity {
                model = ViewModelProvider(it)[MainScreenViewModel::class.java]
                selected?.let { video -> model!!.selectVideo(context.contentResolver, video.uri) }
              }
              if (selected != null)
                withTimeout(5000) {
                  while (model!!.selectedVideo.value == null) delay(50)
                }
              activity.onActivity {
                model!!.cast(
                  server.url(if (download) "/download" else "/video.mp4").toString(),
                  download,
                  request.target,
                  quality,
                  "off",
                  localVideo = selected,
                  automatic = download,
                )
              }
              withTimeout(15_000) {
                while (model!!.uiState.value.castId == null) delay(50)
                model!!.uiState.value.castId!!
              }
            } else data.cast(chosenRequest)
          activity.moveToState(androidx.lifecycle.Lifecycle.State.CREATED)
          var ended: Ended? = null
          val watcher = async {
            data.watch(id) { update ->
              if (update.hasEnded()) ended = update.ended
            }
          }
          val mediaReceived =
            withTimeoutOrNull(90_000) {
              while (received.count > 0 && ended == null) delay(100)
              received.count == 0L
            } == true
          assertTrue(
            "Receiver did not receive transcoded media; $ended; ${service.failure.value}",
            mediaReceived,
          )
          assertTrue("DLNA must fetch the phone's media route", uri.contains("/media/"))
          if (pauseless) {
            withTimeout(15_000) { while (data.playback(id).positionMs == null) delay(100) }
            val played = plays.get()
            val loaded = loads.get()
            data.pause(id, true)
            // A refusal between two states may pass, so a receiver that has Pause is asked once more.
            val pressed = if (samsung) 2 else 1
            assertEquals("Pause is pressed on the receiver", pressed, pauses.get())
            assertEquals("The receiver without Pause is stopped instead", 1, stops.get())
            withTimeout(5000) { while (!data.playback(id).paused) delay(50) }
            val held = data.playback(id)
            assertTrue("The app hears the receiver has no pause of its own", held.pauseless)
            assertFalse("A paused receiver is not resuming", held.resuming)
            delay(3000)
            assertEquals("No stream starts while the viewer holds the cast", played, plays.get())
            assertNull("A pause the receiver lacks does not end the cast: $ended", ended)
            val resuming = data.pause(id, false)
            assertTrue("The app hears the cast is prepared again to resume", resuming.resuming && resuming.pauseless)
            withTimeout(30_000) { while (plays.get() <= played) delay(100) }
            assertEquals("Resume hands the receiver the stream again", loaded + 1, loads.get())
            withTimeout(5000) { while (data.playback(id).paused) delay(50) }
            withTimeout(15_000) { while (data.playback(id).resuming) delay(100) }
            assertTrue("The receiver still has no pause of its own", data.playback(id).pauseless)
            assertEquals("Resume presses no Pause", pressed, pauses.get())
            assertNull("Resume does not end the cast: $ended", ended)
          }
          if (seeks != null) {
            withTimeout(15_000) { while (data.playback(id).positionMs == null) delay(100) }
            assertTrue("The receiver is told it may ask for any position: ${offered.get()}", offered.get().startsWith("npt=0.000-30."))
            val loaded = loads.get()
            data.seek(id, 20_000)
            if (seeks) {
              withTimeout(10_000) { while (answered.get().isEmpty()) delay(25) }
              assertEquals("The receiver asks for its stream from there", listOf("npt=20.000-"), sought.toList())
              val from = answered.get().substringAfter("npt=").substringBefore("-").toDouble()
              assertTrue("It is served the stream from there: ${answered.get()}", from in 10.0..20.0)
              delay(3000)
              assertEquals("The receiver is handed no other stream", loaded, loads.get())
              assertEquals("The receiver is not stopped", 0, stops.get())
            } else {
              withTimeout(30_000) { while (loads.get() == loaded) delay(50) }
              assertEquals("The receiver is stopped once", 1, stops.get())
              assertEquals("It is stopped before it is handed the stream from there", loaded, stoppedAt.get())
            }
            withTimeout(15_000) { while ((data.playback(id).positionMs ?: 0) < 20_000) delay(100) }
            assertNull("The seek does not end the cast: $ended", ended)
          }
          if (samsung && !pauseless && seeks == null) {
            withTimeout(15_000) { while (data.playback(id).positionMs == null) delay(100) }
            val loaded = loads.get()
            val played = plays.get()
            data.pause(id, true)
            assertEquals("The receiver pauses at the first press; it was told ${features.get()}", 1, pauses.get())
            withTimeout(5000) { while (!data.playback(id).paused) delay(50) }
            assertFalse("The receiver has a pause of its own", data.playback(id).pauseless)
            data.pause(id, false)
            withTimeout(5000) { while (data.playback(id).paused) delay(50) }
            assertEquals("Resume presses Play on what the receiver holds", played + 1, plays.get())
            assertEquals("Resume hands the receiver nothing new", loaded, loads.get())
            assertEquals("The receiver is not stopped", 0, stops.get())
          }
          if (resumes) {
            movesWithinItsFile(loadsFor, data, id, loads, target, server.url("/video.mp4").toString()) { uri }
            assertNull("The move does not end the cast: $ended", ended)
          }
          if (speaker) {
            withTimeout(15_000) { while (data.playback(id).positionMs == null) delay(100) }
            val loaded = loads.get()
            val played = plays.get()
            val read = originReads.get()
            val asked = android.os.SystemClock.elapsedRealtime()
            data.seek(id, 20_000)
            withTimeout(10_000) { while (plays.get() <= played) delay(25) }
            val took = android.os.SystemClock.elapsedRealtime() - asked
            assertEquals("The moved stream is handed once", loaded + 1, loads.get())
            assertTrue("The speaker is handed the moved stream at once, not after another read: ${took}ms", took < 3000)
            assertTrue("The moved stream is told apart from the first", uri.contains("moved=1"))
            assertEquals("The source is not read again for a move within what the read holds", read, originReads.get())
            withTimeout(15_000) { while ((data.playback(id).positionMs ?: 0) < 20_000) delay(100) }
            assertNull("The move does not end the cast: $ended", ended)
          }
          if (download) {
            val beganDownload = originStarted.get()
            assertTrue("The origin was never read", beganDownload > 0)
            val minimumFullDownloadMs = (sample.length() / 4096 - 1) * 50
            assertTrue(
              "Casting waited for the full throttled download",
              android.os.SystemClock.elapsedRealtime() - beganDownload < minimumFullDownloadMs,
            )
            assertFalse("A download must not open a webpage", service.browser.active.value)
          }
          if (model != null) {
            val running = model!!
            activity.moveToState(androidx.lifecycle.Lifecycle.State.RESUMED)
            withTimeout(15_000) {
              while (running.uiState.value.phase != CastPhase.Casting) delay(50)
            }
            for (language in listOf(AppLanguage.Italian, AppLanguage.English)) {
              CastOptions(context).language(language)
              activity.recreate()
              activity.onActivity {
                assertSame(running, ViewModelProvider(it)[MainScreenViewModel::class.java])
              }
              // Let the recreated activity rebind while the receiver continues reading media. On a slow
              // phone the receiver may have read it all by now: then no more bytes will come.
              val before = receivedBytes.get()
              withTimeout(5000) {
                while (receivedBytes.get() <= before && !exhausted.get()) delay(50)
              }
              withContext(Dispatchers.Main) {
                assertEquals(id, running.uiState.value.castId)
                assertEquals(CastPhase.Casting, running.uiState.value.phase)
                assertNull(running.uiState.value.error)
                assertSame(api, service.endpoint.value)
                assertFalse(service.stopped.value)
              }
            }
          }
          if (local && quality == "native") {
            val range = URL(uri).openConnection() as HttpURLConnection
            try {
              range.setRequestProperty("Range", "bytes=-16")
              range.readTimeout = 5000
              assertEquals("The receiver can seek in the original file", 206, range.responseCode)
              val size = sample.length()
              assertEquals("bytes ${size - 16}-${size - 1}/$size", range.getHeaderField("Content-Range"))
              assertArrayEquals(
                sample.readBytes().takeLast(16).toByteArray(),
                range.inputStream.use { it.readBytes() },
              )
            } finally {
              range.disconnect()
            }
          }
          if (restart) {
            // The engine publishes where the TV plays once it asked, at most every five seconds.
            val before =
              withTimeoutOrNull(15_000) {
                var heard = data.playback(id)
                while ((heard.positionMs ?: 0) <= 0) {
                  delay(250)
                  heard = data.playback(id)
                }
                heard
              }
            assertTrue(
              "The receiver must report a finite resume position",
              (before?.positionMs ?: 0) > 0,
            )
            val bytesBefore = receivedBytes.get()
            val changed = data.casts().single().preferences.toBuilder().setMaxHeight(1080).build()
            data.restart(id, changed)
            withTimeout(30_000) {
              while (plays.get() < 2 || receivedBytes.get() <= bytesBefore) delay(50)
            }
            assertEquals(
              "Restart keeps the original cast and device lease",
              listOf(id),
              data.casts().map { it.id },
            )
            assertEquals(changed, data.casts().single().preferences)
            val resumed = withTimeout(15_000) {
              var head = data.playback(id)
              while (head.positionMs == null) {
                delay(100)
                head = data.playback(id)
              }
              head
            }
            assertTrue("Restart must keep the full-video position", resumed.positionMs!! >= before!!.positionMs!!)
            assertNull("Restart must not end the cast", ended)
            assertFalse(
              "Restart must keep the engine and private file bridge",
              service.stopped.value,
            )
          }
          if (stalledLive) {
            withTimeout(50_000) { while (plays.get() < 2) delay(100) }
            val active = data.casts().single()
            assertEquals("Automatic recovery keeps the cast identity", id, active.id)
            assertTrue(
              "The live recovery must be visible",
              active.status.casting.automaticRestarts > 0,
            )
            assertNull("A live restart must not end the cast", ended)
          }
          if (pixels) {
            assertTrue(
              "Timed-out Play was not confirmed; $ended",
              withContext(Dispatchers.IO) { confirmed.await(20, TimeUnit.SECONDS) },
            )
            assertTrue(
              "Media stopped after the Play timeout; $ended",
              withContext(Dispatchers.IO) { continued.await(20, TimeUnit.SECONDS) },
            )
            assertNull("The playing cast ended after a missing acknowledgement", ended)
            if (renewing) {
              withTimeout(30_000) {
                while (tickets.get() < 3) delay(100)
              }
              val before = receivedBytes.get()
              withTimeout(15_000) { while (receivedBytes.get() <= before) delay(100) }
              assertNull("The live cast ended after renewed access", ended)
              if (playerPrepared)
                assertEquals("Casting must keep the original player instance", 1, playerPages.get())
              if (denyRenewal) {
                blocked.set(true)
                withTimeout(45_000) { watcher.await() }
                assertTrue(
                  "Rejected renewal must fail instead of completing: $ended",
                  ended?.hasFailed() == true,
                )
                assertTrue(ended!!.failed.message, ended!!.failed.message.contains("403"))
              }
            }
          }
          if (nativeQuality) {
            withTimeout(15_000) {
              while (synchronized(nativeMedia) { nativeMedia.size() } < 128 * 1024) delay(100)
            }
            val captured = File.createTempFile("castor-native-quality", ".ts", context.cacheDir)
            try {
              captured.writeBytes(synchronized(nativeMedia) { nativeMedia.toByteArray() })
              val probe =
                ProcessBuilder(
                    "${context.applicationInfo.nativeLibraryDir}/libffprobe.so",
                    "-v",
                    "error",
                    "-select_streams",
                    "v:0",
                    "-show_entries",
                    "stream=height",
                    "-of",
                    "csv=p=0",
                    captured.path,
                  )
                  .apply {
                    environment()["LD_LIBRARY_PATH"] = context.applicationInfo.nativeLibraryDir
                  }
                  .start()
              val output = probe.inputStream.bufferedReader().readText()
              val errors = probe.errorStream.bufferedReader().readText()
              assertEquals(errors, 0, probe.waitFor())
              assertEquals(
                "Native output must retain the 1440p selected source: $output",
                setOf("1440"),
                output
                  .lineSequence()
                  .map { it.trim().trim(',') }
                  .filter { it.isNotBlank() }
                  .toSet(),
              )
            } finally {
              captured.delete()
            }
          }
          if (nativeQuality) {
            withTimeout(20_000) { watcher.await() }
            assertTrue(
              "The finite native-quality clip must complete: $ended",
              ended?.hasCompleted() == true,
            )
          } else if (!denyRenewal) {
            if (model != null) withContext(Dispatchers.Main) { model!!.stop() } else data.stop(id)
            withTimeout(20_000) { watcher.await() }
            assertTrue(
              "Stop must deliver an explicit stopped result: $ended",
              ended?.hasStopped() == true,
            )
            if (model != null) {
              withTimeout(5000) {
                while (model!!.uiState.value.phase != CastPhase.Stopped) delay(50)
              }
              assertNull(model!!.uiState.value.error)
            }
            if (resumes)
              beginsWhereItWasLeft(loadsFor, data, request.target, server.url("/video.mp4").toString(), loads, target) { uri }
          }
        } finally {
          fetches.cancel()
          server.shutdown()
          selected?.let { context.contentResolver.delete(it.uri, null, null) }
          sample.delete()
        }
      } finally {
        context.unbindService(connection)
        context.stopService(Intent(context, CastorService::class.java))
      }
    }
  }

  @Test
  fun browserCapturesVideoAndCancellationClosesThePage() = runBlocking {
    val server = MockWebServer()
    server.dispatcher =
      object : Dispatcher() {
        override fun dispatch(request: RecordedRequest) =
          when (request.path) {
            "/watch" ->
              MockResponse()
                .setHeader("Content-Type", "text/html")
                .setHeader("Set-Cookie", "session=fixture; Path=/")
                .setBody("<video controls autoplay src='/video'></video>")
            else -> MockResponse().setHeader("Content-Type", "text/html").setBody("<p>Fixture</p>")
          }
      }
    server.start()
    val resolver = withContext(Dispatchers.Main) { BrowserResolver(context) }
    try {
      val result =
        resolver.resolve(
          ResolveRequest.newBuilder().addUrls(server.url("/watch").toString()).build()
        )
      val candidate = result.streamsList.first { it.stream.url.endsWith("/video") }
      assertEquals(server.url("/watch").toString(), candidate.sourcePage)
      assertTrue(candidate.stream.headersMap["Cookie"].orEmpty().contains("session=fixture"))
      assertFalse(resolver.active.value)
      val waiting = launch {
        resolver.resolve(
          ResolveRequest.newBuilder().addUrls(server.url("/empty").toString()).build()
        )
      }
      withTimeout(5000) { resolver.active.first { it } }
      waiting.cancelAndJoin()
      assertFalse(resolver.active.value)
    } finally {
      withContext(Dispatchers.Main) { resolver.close() }
      server.shutdown()
    }
  }

  private fun grantPermissions() {
    if (android.os.Build.VERSION.SDK_INT >= 33)
      instrumentation.uiAutomation
        .executeShellCommand(
          "pm grant ${context.packageName} android.permission.POST_NOTIFICATIONS"
        )
        .close()
    if (android.os.Build.VERSION.SDK_INT >= 37)
      instrumentation.uiAutomation
        .executeShellCommand(
          "pm grant ${context.packageName} android.permission.ACCESS_LOCAL_NETWORK"
        )
        .close()
  }

  private fun xml(body: String) =
    MockResponse().setHeader("Content-Type", "text/xml; charset=utf-8").setBody(body)

  private fun pixelSegment(ts: ByteArray): ByteArray {
    val compressed =
      java.io
        .ByteArrayOutputStream()
        .apply {
          java.util.zip.GZIPOutputStream(this).use { it.write(ts) }
        }
        .toByteArray()
    val width = 128
    // Start in the last color channel of the first row, so the header spans two rows.
    val prefixSize = width * 3 - 1
    val payload =
      java.nio.ByteBuffer.allocate(prefixSize + 12 + compressed.size)
        .apply { position(prefixSize) }
        .put("TIKTIKPX".toByteArray())
        .putInt(compressed.size)
        .put(compressed)
        .array()
    val height = (payload.size + width * 3 - 1) / (width * 3)
    val colors =
      IntArray(width * height) { index ->
        fun channel(at: Int) = if (at < payload.size) payload[at].toInt() and 255 else 0
        android.graphics.Color.rgb(
          channel(index * 3),
          channel(index * 3 + 1),
          channel(index * 3 + 2),
        )
      }
    val bitmap =
      android.graphics.Bitmap.createBitmap(
        colors,
        width,
        height,
        android.graphics.Bitmap.Config.ARGB_8888,
      )
    return try {
      java.io
        .ByteArrayOutputStream()
        .apply {
          check(bitmap.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, this))
        }
        .toByteArray()
    } finally {
      bitmap.recycle()
    }
  }

  private val description =
    """<root xmlns="urn:schemas-upnp-org:device-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><device><deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType><friendlyName>Android fixture TV</friendlyName><UDN>uuid:castor-android-fixture</UDN><serviceList><service><serviceType>urn:schemas-upnp-org:service:ConnectionManager:1</serviceType><serviceId>urn:upnp-org:serviceId:ConnectionManager</serviceId><SCPDURL>/cm.xml</SCPDURL><controlURL>/cm</controlURL><eventSubURL>/events</eventSubURL></service><service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><serviceId>urn:upnp-org:serviceId:AVTransport</serviceId><SCPDURL>/av.xml</SCPDURL><controlURL>/av</controlURL><eventSubURL>/events</eventSubURL></service></serviceList></device></root>"""
}
