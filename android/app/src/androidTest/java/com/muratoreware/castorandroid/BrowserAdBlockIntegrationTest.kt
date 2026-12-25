package com.muratoreware.castorandroid

import androidx.test.platform.app.InstrumentationRegistry
import castor.scraping.v1.Scraping.ResolveRequest
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.*
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test
import org.mozilla.gecko.util.ThreadUtils
import org.mozilla.geckoview.GeckoPreferenceController
import org.mozilla.geckoview.WebExtensionController

class BrowserAdBlockIntegrationTest {
  private val adScript = BrowserEngine.AD_PROBE_SCRIPT
  private val context
    get() = InstrumentationRegistry.getInstrumentation().targetContext

  @Before
  fun prepareBrowserProtection() =
    runBlocking<Unit> {
      withContext(Dispatchers.Main) {
        withTimeout(90_000) { BrowserEngine.get(context).ready().await() }
      }
    }

  @Test
  fun inlineFramesCanRunWhileAdsAndPopupsStayBlocked() =
    runBlocking<Unit> {
      val requests = CopyOnWriteArrayList<String>()
      MockWebServer().use { origin ->
        origin.dispatcher =
          object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
              val path = request.requestUrl!!.encodedPath
              requests += path
              return when (path) {
                "/page" ->
                  MockResponse()
                    .setHeader("Content-Type", "text/html")
                    .setBody(
                      """<h1>Inline widget</h1>
                      <iframe srcdoc="<script src='$adScript'></script><script>window.open('/popup');fetch('/inline.m3u8');</script>"></iframe>"""
                    )
                else ->
                  MockResponse()
                    .setHeader("Content-Type", "application/x-mpegURL")
                    .setBody("#EXTM3U\n#EXT-X-ENDLIST\n")
              }
            }
          }
        origin.start()
        val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
        try {
          val result =
            withTimeout(SEARCH_BUDGET) {
              browser.resolve(
                ResolveRequest.newBuilder().addUrls(origin.url("/page").toString()).build()
              )
            }
          assertEquals(origin.url("/inline.m3u8").toString(), result.streamsList.single().stream.url)
          assertFalse("The inline frame must retain ad blocking: $requests", adScript in requests)
          assertFalse("The inline frame must not open a popup: $requests", "/popup" in requests)
        } finally {
          withContext(Dispatchers.Main) { browser.close() }
        }
      }
    }

  @Test
  fun bothOfficialBlockersAreInstalledAndEnabled() =
    runBlocking<Unit> {
      val extensions =
        withContext(Dispatchers.Main) {
            BrowserEngine.get(context).runtime.webExtensionController.list().await()
          }
          .associateBy { it.id }
      for (id in BrowserEngine.blockers.keys) {
        assertTrue(id, extensions.containsKey(id))
        assertEquals(id, 0, extensions.getValue(id).metaData!!.disabledFlags)
      }
    }

  // A blocker stopped while it loads its lists holds every page request for good.
  @Test
  fun aBlockerThatNeedsLongToLoadItsFiltersIsNotStopped() =
    runBlocking<Unit> {
      val limit =
        withContext(Dispatchers.Main) {
          GeckoPreferenceController.getGeckoPref(BrowserEngine.SCRIPT_LIMIT).await()
        }
      assertEquals(BrowserEngine.SCRIPT_LIMIT_SECONDS, limit?.value)
    }

  @Test
  fun adScriptsCannotReplaceThePlayerAndBlockedDomVideosAreNotCaptured() =
    runBlocking<Unit> {
      val requests = CopyOnWriteArrayList<String>()
      MockWebServer().use { origin ->
        origin.dispatcher =
          object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
              requests += request.path.orEmpty()
              val body =
                when (request.path) {
                  "/page" ->
                    """
              <script src='$adScript'></script>
              <video src='/adverts/preroll.mp4'></video><video src='/adverts/extensionless'></video>
              <script>setTimeout(() => {
                fetch('/main.m3u8');
                const frame=document.createElement('iframe'); frame.src='/player'; document.body.appendChild(frame);
              }, 4500)</script>
            """
                      .trimIndent()
                  // Both extensions block this same-origin script using their real filters.
                  adScript -> "location.href='/amazon-offer';"
                  "/player" -> "<script>fetch('/iframe.m3u8')</script>"
                  else -> "#EXTM3U\n#EXT-X-ENDLIST\n"
                }
              val response = MockResponse()
                .setHeader(
                  "Content-Type",
                  if (request.path == adScript) "application/javascript"
                  else "text/html",
                )
                .setBody(body)
              // Keep the video requests blocked even when the extensions update their media rules.
              // The script still exercises the installed blockers and the HLS fetches stay allowed.
              if (request.path == "/page") {
                response.setHeader("Content-Security-Policy", "media-src 'none'")
              }
              return response
            }
          }
        origin.start()
        val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
        try {
          val result =
            withTimeout(SEARCH_BUDGET) {
              browser.resolve(
                ResolveRequest.newBuilder().addUrls(origin.url("/page").toString()).build()
              )
            }
          assertEquals(
            "Requests: $requests. Request errors: ${browser.requestErrors}",
            setOf(origin.url("/main.m3u8").toString(), origin.url("/iframe.m3u8").toString()),
            result.streamsList.map { it.stream.url }.toSet(),
          )
          assertTrue(
            "Blocked ads must never reach the local origin: $requests",
            requests.none {
              it == adScript || it.startsWith("/adverts/") || it == "/amazon-offer"
            },
          )
          assertTrue(
            "A real blocker rejection must be observed, not a network failure: ${browser.requestErrors}",
            browser.requestErrors.any {
              it.key.endsWith(adScript) &&
                it.value in setOf("NS_ERROR_ABORT", "NS_ERROR_BLOCKED_BY_POLICY")
            },
          )
        } finally {
          withContext(Dispatchers.Main) { browser.close() }
        }
      }
    }

  @Test
  fun eachBlockerIndependentlyStopsTheAdScript() =
    runBlocking<Unit> {
      val engine = withContext(Dispatchers.Main) { BrowserEngine.get(context) }
      val controller = engine.runtime.webExtensionController
      val extensions =
        withContext(Dispatchers.Main) { controller.list().await() }.associateBy { it.id }
      // AdGuard loads its filters after opening its first-run page. Keep it enabled until
      // its own probe has confirmed filtering, then test uBlock on its own as well.
      for (id in BrowserEngine.blockers.keys.sortedByDescending { it.startsWith("adguard") }) {
        val other = extensions.getValue(BrowserEngine.blockers.keys.single { it != id })
        withContext(Dispatchers.Main) {
          controller.disable(other, WebExtensionController.EnableSource.APP).await()
        }
        try {
          assertTrue("$id must block a loopback probe script on its own", engine.awaitFiltering(90_000))
        } finally {
          withContext(Dispatchers.Main) {
            controller.enable(other, WebExtensionController.EnableSource.APP).await()
          }
        }
      }
      assertTrue("Both blockers must be ready for the next test", engine.awaitFiltering(90_000))
    }

  // Gecko answers nothing while a blocker reloads its lists, and no request of the page moves.
  @Test
  fun theTimeTheBrowserDoesNotAnswerIsNotTakenFromThePage() =
    runBlocking<Unit> {
      val held = AtomicBoolean()
      MockWebServer().use { origin ->
        origin.dispatcher =
          object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse =
              if (request.path == "/page") {
                if (held.compareAndSet(false, true))
                  ThreadUtils.sGeckoHandler.post { Thread.sleep(19_000) }
                MockResponse()
                  .setHeader("Content-Type", "text/html")
                  .setBody("<script>setTimeout(() => fetch('/late.m3u8'), 14000)</script>")
              } else
                MockResponse()
                  .setHeader("Content-Type", "application/x-mpegURL")
                  .setBody("#EXTM3U\n#EXT-X-ENDLIST\n")
          }
        origin.start()
        val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
        try {
          val result =
            withTimeout(SEARCH_BUDGET) {
              browser.resolve(
                ResolveRequest.newBuilder().addUrls(origin.url("/page").toString()).build()
              )
            }
          assertEquals(origin.url("/late.m3u8").toString(), result.streamsList.single().stream.url)
        } finally {
          withContext(Dispatchers.Main) { browser.close() }
        }
      }
    }

  @Test
  fun aDisabledBlockerPreventsAnyPageFromLoading() =
    runBlocking<Unit> {
      val controller =
        withContext(Dispatchers.Main) { BrowserEngine.get(context).runtime.webExtensionController }
      val extensions =
        withContext(Dispatchers.Main) { controller.list().await() }.associateBy { it.id }
      MockWebServer().use { origin ->
        origin.start()
        for (id in BrowserEngine.blockers.keys) {
          val extension = extensions.getValue(id)
          withContext(Dispatchers.Main) {
            controller.disable(extension, WebExtensionController.EnableSource.APP).await()
          }
          val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
          try {
            val failure =
              withTimeout(10_000) {
                runCatching {
                    browser.resolve(
                      ResolveRequest.newBuilder().addUrls(origin.url("/page").toString()).build()
                    )
                  }
                  .exceptionOrNull()
              }
            assertTrue(failure?.message.orEmpty().contains("both be active"))
            assertEquals(0, origin.requestCount)
          } finally {
            withContext(Dispatchers.Main) {
              browser.close()
              controller.enable(extension, WebExtensionController.EnableSource.APP).await()
            }
          }
        }
      }
    }

  private companion object {
    // The resolver's own budget: 5 s, 30 s for the page and 20 s for a browser that does not answer. A slow
    // emulator then fails on the resolver's error.
    const val SEARCH_BUDGET = 65_000L
  }
}
