package com.muratoreware.castorandroid.ui.main

import android.graphics.Bitmap
import android.graphics.Color
import android.view.MotionEvent
import androidx.activity.ComponentActivity
import androidx.activity.enableEdgeToEdge
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.test.platform.app.InstrumentationRegistry
import castor.scraping.v1.Scraping.ResolveRequest
import com.muratoreware.castorandroid.BrowserEngine
import com.muratoreware.castorandroid.BrowserResolver
import com.muratoreware.castorandroid.theme.CastorTheme
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.*
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.*
import org.junit.Before
import org.junit.Rule
import org.junit.Test

class BrowserPresentationTest {
  @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

  @Before
  fun prepareBrowserProtection() =
    runBlocking<Unit> {
      withContext(Dispatchers.Main) {
        BrowserEngine.get(InstrumentationRegistry.getInstrumentation().targetContext)
          .ready()
          .await()
      }
    }

  @Before
  fun keepFixtureVisible() {
    compose.runOnUiThread {
      compose.activity.enableEdgeToEdge()
      compose.activity.window.addFlags(android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
      val activity =
        android.content.ComponentName(
          compose.activity,
          com.muratoreware.castorandroid.MainActivity::class.java,
        )
      @Suppress("DEPRECATION")
      val softInputMode = compose.activity.packageManager.getActivityInfo(activity, 0).softInputMode
      compose.activity.window.setSoftInputMode(softInputMode)
    }
  }

  @Test
  fun aCastFromAPageShowsAndHidesThatPageOnRequest() =
    runBlocking<Unit> {
      val context = InstrumentationRegistry.getInstrumentation().targetContext
      val server = MockWebServer()
      server.dispatcher =
        object : Dispatcher() {
          override fun dispatch(request: RecordedRequest) =
            MockResponse().setHeader("Content-Type", "text/html").setBody("<p>Live channel</p>")
        }
      server.start()
      val address = server.url("/watch").toString()
      val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
      val model = MainScreenViewModel()
      val cast =
        castor.v1.CastOuterClass.Cast.newBuilder()
          .setSource(
            castor.v1.CastOuterClass.Source.newBuilder()
              .setPages(castor.v1.CastOuterClass.Source.Pages.newBuilder().addUrls(address))
          )
          .build()
      model.uiState.value =
        castingScreenState(castId = "page-cast", activeCast = cast, phase = CastPhase.Casting)
      compose.setContent { CastorTheme { MainScreen(model, browser, "", {}) } }
      try {
        compose.onNodeWithTag("page-browser").assertDoesNotExist()
        compose.onNodeWithTag("page-toggle").performScrollTo().performClick()
        withTimeout(30_000) { while (browser.page.value?.loading != false) delay(100) }
        assertEquals(address, browser.page.value?.url)
        assertNull(browser.page.value?.error)
        compose.onNodeWithTag("page-browser").assertExists()
        compose
          .onNodeWithText(context.getString(com.muratoreware.castorandroid.R.string.page_check_help))
          .assertExists()
        compose.onNodeWithTag("page-toggle").performScrollTo().performClick()
        compose.waitForIdle()
        assertNull(browser.page.value)
        compose.onNodeWithTag("page-browser").assertDoesNotExist()
      } finally {
        server.shutdown()
        withContext(Dispatchers.Main) { browser.close() }
      }
    }

  @Test
  fun focusedInputKeepsPageGesturesAndWebButtonsUsable() =
    runBlocking<Unit> {
      val instrumentation = InstrumentationRegistry.getInstrumentation()
      val context = instrumentation.targetContext
      val server = MockWebServer()
      val state = java.util.concurrent.atomic.AtomicReference(org.json.JSONObject())
      val clicks = AtomicInteger()
      server.dispatcher =
        object : Dispatcher() {
          override fun dispatch(request: RecordedRequest): MockResponse {
            when (request.requestUrl?.encodedPath) {
              "/state" -> {
                val latest = org.json.JSONObject(request.requestUrl!!.queryParameter("value")!!)
                state.updateAndGet { previous ->
                  if (latest.getInt("revision") > previous.optInt("revision")) latest else previous
                }
              }
              "/clicked" -> clicks.incrementAndGet()
              else ->
                return MockResponse()
                  .setHeader("Content-Type", "text/html")
                  .setBody(
                    """<meta name="viewport" content="width=device-width,initial-scale=1">
                <style>html,body{margin:0;width:100%;height:100%;overflow:hidden}#scroll{width:100%;height:100%;overflow:auto}main{width:2400px;height:2400px;background:#217a39}
                header{position:fixed;left:0;top:0;z-index:1;background:white;padding:8px}
                input,button{box-sizing:border-box;height:44px;font-size:16px}input{width:180px;background:#b2dfdb}
                button{display:block;width:180px;margin-top:8px}</style>
                <header><input id="name" aria-label="Fixture username"><button id="submit" onclick="fetch('/clicked')">Test button</button></header>
                <div id="scroll"><main>Scrollable form fixture</main></div>
                <script>let revision=0; const report=()=>fetch('/state?value='+encodeURIComponent(JSON.stringify({
                  revision:++revision,
                  x:document.querySelector('#scroll').scrollLeft,y:document.querySelector('#scroll').scrollTop,w:innerWidth,h:innerHeight,scale:devicePixelRatio*visualViewport.scale,text:document.querySelector('input').value,
                  focused:document.activeElement===document.querySelector('input')})));
                document.querySelector('#scroll').addEventListener('scroll',report);addEventListener('resize',report);
                new ResizeObserver(report).observe(document.documentElement);
                document.querySelector('input').addEventListener('input',report);
                document.querySelector('input').addEventListener('focus',report);
                document.querySelector('input').addEventListener('blur',report);
                report();
                requestAnimationFrame(()=>requestAnimationFrame(report));</script>"""
                  )
            }
            return MockResponse().setHeader("Content-Type", "application/json").setBody("{}")
          }
        }
      server.start()
      val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
      val model = MainScreenViewModel()
      model.uiState.value =
        castingScreenState(ready = true, castId = "form-fixture", phase = CastPhase.Extracting)
      compose.setContent { CastorTheme { MainScreen(model, browser, "", {}) } }
      val pending = async {
        runCatching {
          browser.resolve(
            ResolveRequest.newBuilder().addUrls(server.url("/form").toString()).build()
          )
        }
      }
      fun visible() =
        android.graphics.Rect().also { rect ->
          compose.runOnIdle {
            val view = browser.view
            assertTrue("The browser must still be attached", view.isAttachedToWindow)
            assertTrue("The browser must be visible", view.getLocalVisibleRect(rect))
            val screen = IntArray(2)
            view.getLocationOnScreen(screen)
            rect.offset(screen[0], screen[1])
          }
        }
      fun imeVisible(): Boolean {
        var shown = false
        compose.runOnIdle {
          shown =
            ViewCompat.getRootWindowInsets(browser.view)
              ?.isVisible(WindowInsetsCompat.Type.ime()) == true
        }
        return shown
      }
      suspend fun tapPage(cssX: Float, cssY: Float, reacted: () -> Boolean): Boolean =
        browserTap(5_000, reacted) {
          val location = IntArray(2)
          compose.runOnIdle { browser.view.getLocationOnScreen(location) }
          val scale = state.get().getDouble("scale").toFloat()
          location[0] + cssX * scale to location[1] + cssY * scale
        }
      try {
        val attached = withTimeoutOrNull(10_000) {
          while (true) {
            compose.waitForIdle()
            if (browser.page.value != null) break
            delay(100)
          }
        }
        assertNotNull("The browser must open the form; page=${browser.page.value}", attached)
        // Gecko can report a zero viewport until Compose scrolls the browser into view.
        compose.onNodeWithTag("page-browser").performScrollTo()
        val reported = withTimeoutOrNull(10_000) {
          while (state.get().optInt("w") <= 0) delay(100)
        }
        assertNotNull("The loaded form must report its viewport; page=${browser.page.value} DOM=${state.get()}", reported)
        val origin = IntArray(2)
        val scale = state.get().getDouble("scale")
        val dx = (70 * scale).toInt()
        val dy = (28 * scale).toInt()
        waitForBrowserPixel(browser, origin, dx, dy, Color.rgb(178, 223, 219)).recycle()
        val inputReady =
          // Android's insets and Gecko's asynchronous DOM report can arrive in either order.
          browserTap(10_000, { imeVisible() && state.get().optBoolean("focused") }) {
            (origin[0] + dx).toFloat() to (origin[1] + dy).toFloat()
          }
        java.io
          .File(context.getExternalFilesDir(null), "browser-keyboard-fixture.png")
          .outputStream()
          .use {
            instrumentation.uiAutomation
              .takeScreenshot()
              .compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it)
          }
        assertTrue(
          "Tapping the form must focus the input and open the keyboard; IME=${imeVisible()} browser=${visible()} DOM=${state.get()}",
          inputReady,
        )
        // Extraction can finish while the user is entering a login. Preserve interaction
        // through the real busy-to-retained-page layout change, with the IME still open.
        assertNotNull(withTimeout(40_000) { pending.await() }.exceptionOrNull())
        compose.runOnIdle {
          model.uiState.value = MainScreenUiState(ready = true, idlePhase = CastPhase.Failed)
        }
        compose.waitForIdle()
        delay(500)
        val before = visible()
        val initialY = state.get().optInt("y")
        // The bottom controls can cover even the measured center when the keyboard expands.
        // Start on the upper right of the page, beside the form and above those controls.
        browserTouchGesture(
          before.left + before.width() * .75f,
          before.top + before.height() * .3f,
          0f,
          -minOf(before.height() * .3f, 180f),
        )
        val scrolledVertically = withTimeoutOrNull(5_000) {
          while (state.get().optInt("y") <= initialY + 10) delay(100)
          true
        } == true
        assertTrue(
          "Typing must not give webpage scrolling to Castor; before=$before after=${visible()} DOM=${state.get()} IME=${imeVisible()}",
          scrolledVertically,
        )
        assertEquals(
          "The app must stay in place during a webpage gesture with the keyboard open",
          before.top,
          visible().top,
        )
        val horizontal = visible()
        val initialX = state.get().optInt("x")
        browserTouchGesture(
          horizontal.left + horizontal.width() * .75f,
          horizontal.top + horizontal.height() * .3f,
          -horizontal.width() * .6f,
          0f,
        )
        assertTrue(
          "Horizontal page scrolling must also survive typing; DOM=${state.get()}",
          withTimeoutOrNull(5_000) {
            while (state.get().optInt("x") <= initialX + 10) delay(100)
            true
          } == true,
        )
        assertTrue("The button test must start with the real keyboard visible", imeVisible())
        val clickedOverKeyboard = tapPage(70f, 80f) { clicks.get() == 1 }
        assertTrue(
          "The webpage button must react while the keyboard is open; DOM=${state.get()} rect=${visible()}",
          clickedOverKeyboard,
        )
        // The button may blur the input and start hiding the IME. Wait for a focused input
        // again before pressing Back so it always goes to the keyboard.
        val focusedAgain = tapPage(70f, 28f) { imeVisible() && state.get().optBoolean("focused") }
        assertTrue(
          "The input must have focus again before pressing Back; DOM=${state.get()}",
          focusedAgain,
        )
        assertTrue(
          instrumentation.uiAutomation.performGlobalAction(
            android.accessibilityservice.AccessibilityService.GLOBAL_ACTION_BACK
          )
        )
        assertTrue(
          "Back must hide the keyboard",
          withTimeoutOrNull(5_000) {
            while (imeVisible()) delay(100)
            true
          } == true,
        )
        delay(400)
        val clickedAfterwards = tapPage(70f, 80f) { clicks.get() == 2 }
        assertTrue(
          "The webpage button must react after hiding the keyboard; DOM=${state.get()} rect=${visible()}",
          clickedAfterwards,
        )
        compose
          .onNodeWithContentDescription(context.getString(com.muratoreware.castorandroid.R.string.close))
          .performScrollTo()
          .performClick()
        compose.runOnIdle {
          assertNull(
            "The native Close button must dismiss the retained browser",
            browser.page.value,
          )
        }
      } finally {
        pending.cancelAndJoin()
        withContext(Dispatchers.Main) { browser.close() }
        server.shutdown()
      }
    }

  @Test
  fun pageOwnsBothScrollAxesAndGesturesOutsideStillScrollTheApp() =
    runBlocking<Unit> {
      val context = InstrumentationRegistry.getInstrumentation().targetContext
      val server = MockWebServer()
      val domX = AtomicInteger()
      val domY = AtomicInteger()
      val painted = AtomicInteger()
      val viewport = java.util.concurrent.atomic.AtomicReference("")
      server.dispatcher =
        object : Dispatcher() {
          override fun dispatch(request: RecordedRequest): MockResponse {
            if (request.requestUrl?.encodedPath == "/position") {
              domX.set(request.requestUrl!!.queryParameter("x")!!.toInt())
              domY.set(request.requestUrl!!.queryParameter("y")!!.toInt())
              painted.incrementAndGet()
              viewport.set(request.requestUrl.toString())
              return MockResponse().setHeader("Content-Type", "application/json").setBody("{}")
            }
            return MockResponse()
              .setHeader("Content-Type", "text/html")
              .setBody(
                """<meta name="viewport" content="width=device-width,initial-scale=1">
      <style>html,body{margin:0}main{width:2400px;height:2400px;background:#217a39}</style>
      <main>Scrollable fixture</main>
      <script>
      const report=()=>fetch('/position?x='+scrollX+'&y='+scrollY+'&w='+innerWidth+'&h='+innerHeight+'&sw='+document.scrollingElement.scrollWidth+'&sh='+document.scrollingElement.scrollHeight);
      addEventListener('scroll',report);
      requestAnimationFrame(()=>requestAnimationFrame(report));
      </script>"""
              )
          }
        }
      server.start()
      val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
      val model = MainScreenViewModel()
      model.uiState.value =
        castingScreenState(ready = true, castId = "scroll-fixture", phase = CastPhase.Extracting)
      compose.setContent { CastorTheme { MainScreen(model, browser, "", {}) } }
      val pending = async {
        browser.resolve(ResolveRequest.newBuilder().addUrls(server.url("/page").toString()).build())
      }
      val scrollX = AtomicInteger()
      val scrollY = AtomicInteger()
      fun visible(): android.graphics.Rect =
        android.graphics.Rect().also { rect ->
          compose.runOnIdle { assertTrue(browser.view.getGlobalVisibleRect(rect)) }
        }
      fun swipe(x: Float, y: Float, dx: Float, dy: Float) {
        val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
        val began = android.os.SystemClock.uptimeMillis()
        for (step in 0..21) {
          val action =
            when (step) {
              0 -> MotionEvent.ACTION_DOWN
              21 -> MotionEvent.ACTION_UP
              else -> MotionEvent.ACTION_MOVE
            }
          val fraction = minOf(step, 20) / 20f
          val pointer =
            MotionEvent.PointerProperties().apply {
              id = 0
              toolType = MotionEvent.TOOL_TYPE_FINGER
            }
          val coordinates =
            MotionEvent.PointerCoords().apply {
              this.x = x + dx * fraction
              this.y = y + dy * fraction
              pressure = 1f
              size = 1f
            }
          val event =
            MotionEvent.obtain(
              began,
              android.os.SystemClock.uptimeMillis(),
              action,
              1,
              arrayOf(pointer),
              arrayOf(coordinates),
              0,
              0,
              1f,
              1f,
              0,
              0,
              android.view.InputDevice.SOURCE_TOUCHSCREEN,
              0,
            )
          try {
            assertTrue(automation.injectInputEvent(event, true))
          } finally {
            event.recycle()
          }
          android.os.SystemClock.sleep(16)
        }
      }
      try {
        withTimeout(10_000) {
          while (browser.page.value?.loading != false || painted.get() == 0) delay(100)
        }
        withContext(Dispatchers.Main) {
          browser.view.session!!.scrollDelegate =
            object : org.mozilla.geckoview.GeckoSession.ScrollDelegate {
              override fun onScrollChanged(
                session: org.mozilla.geckoview.GeckoSession,
                x: Int,
                y: Int,
              ) {
                scrollX.set(x)
                scrollY.set(y)
              }
            }
        }
        compose.waitForIdle()
        delay(500)
        val first = visible()
        swipe(first.exactCenterX(), first.top + first.height() * .8f, 0f, -first.height() * .6f)
        delay(400)
        assertTrue(
          "The webpage must scroll vertically instead of its Compose parent; browser=$first height=${browser.view.height} DOM=${domY.get()} native=${scrollY.get()} after=${visible()} viewport=${viewport.get()}",
          domY.get() > 10 || scrollY.get() > 10,
        )
        val afterVertical = visible()
        assertEquals(
          "A gesture in the browser must keep the app in place",
          first.top,
          afterVertical.top,
        )
        swipe(
          afterVertical.left + afterVertical.width() * .8f,
          afterVertical.exactCenterY(),
          -afterVertical.width() * .6f,
          0f,
        )
        delay(400)
        assertTrue("The webpage must scroll horizontally", domX.get() > 10 || scrollX.get() > 10)
        val beforeOuter = visible()
        swipe(beforeOuter.exactCenterX(), beforeOuter.top - 180f, 0f, 120f)
        delay(400)
        assertTrue(
          "Gestures outside the browser must still scroll Castor",
          visible().top > beforeOuter.top + 10,
        )
      } finally {
        pending.cancelAndJoin()
        withContext(Dispatchers.Main) { browser.close() }
        server.shutdown()
      }
    }

  @Test
  fun embeddedPagePaintsAndCapturesVideoAfterARealTap() =
    runBlocking<Unit> {
      val context = InstrumentationRegistry.getInstrumentation().targetContext
      val popupRequests = AtomicInteger()
      val server = MockWebServer()
      server.dispatcher =
        object : Dispatcher() {
          override fun dispatch(request: RecordedRequest): MockResponse {
            if (request.path?.startsWith("/popup") == true) popupRequests.incrementAndGet()
            return MockResponse()
              .setHeader("Content-Type", "text/html")
              .setBody(
                """<meta name="viewport" content="width=device-width,initial-scale=1">
          <style>html,body{margin:0;height:100%;background:#217a39}button{position:fixed;inset:0;width:100%;height:100%;background:#217a39;color:white;border:0;font-size:24px}</style>
          <button onclick="window.open('/popup-window'); const a=document.createElement('a'); a.href='/popup-link'; a.target='_blank'; document.body.appendChild(a); a.click(); fetch('/manual.m3u8')">Play test video</button>"""
              )
          }
        }
      server.start()
      val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
      val model = MainScreenViewModel()
      model.uiState.value =
        castingScreenState(
          ready = true,
          castId = "interactive-fixture",
          phase = CastPhase.Extracting,
          activeCast =
            castor.v1.CastOuterClass.Cast.newBuilder()
              .setSource(
                castor.v1.CastOuterClass.Source.newBuilder()
                  .setPages(
                    castor.v1.CastOuterClass.Source.Pages.newBuilder()
                      .addUrls(server.url("/page").toString())
                  )
              )
              .build(),
        )
      compose.setContent { CastorTheme { MainScreen(model, browser, "", {}) } }
      val pending = async {
        browser.resolve(ResolveRequest.newBuilder().addUrls(server.url("/page").toString()).build())
      }
      try {
        val location = IntArray(2)
        withTimeout(10_000) {
          while (true) {
            var ready = false
            compose.runOnIdle {
              ready =
                browser.view.isShown &&
                  browser.view.height > 0 &&
                  browser.page.value?.loading == false
            }
            if (ready) break
            delay(100)
          }
        }
        compose.runOnIdle {
          browser.dismissPage()
          assertNotNull("Dismiss must not interrupt an active resolution", browser.page.value)
        }
        // The production automatic scroll must expose the browser; do not repair it in the test.
        val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
        val screenshot = waitForBrowserPixel(browser, location, 20, 20, Color.rgb(33, 122, 57))
        val x = location[0] + 20
        val y = location[1] + 20
        var whiteTextPixels = 0
        val width = browser.view.width
        val height = browser.view.height
        for (sy in location[1] until minOf(location[1] + height, screenshot.height)) {
          for (sx in location[0] until minOf(location[0] + width, screenshot.width)) {
            val pixel = screenshot.getPixel(sx, sy)
            if (Color.red(pixel) > 225 && Color.green(pixel) > 225 && Color.blue(pixel) > 225)
              whiteTextPixels++
          }
        }
        assertTrue(
          "The player must paint its Play text as well as its background",
          whiteTextPixels > 50,
        )
        java.io
          .File(context.getExternalFilesDir(null), "page-player-fixture.png")
          .outputStream()
          .use { screenshot.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it) }
        val now = android.os.SystemClock.uptimeMillis()
        for ((action, time) in
          listOf(MotionEvent.ACTION_DOWN to now, MotionEvent.ACTION_UP to now + 50)) {
          MotionEvent.obtain(now, time, action, x.toFloat(), y.toFloat(), 0).let {
            automation.injectInputEvent(it, true)
            it.recycle()
          }
        }
        val result = withTimeout(10_000) { pending.await() }
        assertTrue(result.streamsList.any { it.stream.url.endsWith("/manual.m3u8") })
        assertEquals(
          "Play must not load popups or replace the embedded player",
          0,
          popupRequests.get(),
        )
      } finally {
        pending.cancelAndJoin()
        withContext(Dispatchers.Main) { browser.close() }
        server.shutdown()
      }
    }

  @Test
  fun missingStreamKeepsThePageAndRetryPreservesTheUsersPlayClick() =
    runBlocking<Unit> {
      val context = InstrumentationRegistry.getInstrumentation().targetContext
      val loads = AtomicInteger()
      val server = MockWebServer()
      server.dispatcher =
        object : Dispatcher() {
          override fun dispatch(request: RecordedRequest): MockResponse {
            if (request.path == "/page") loads.incrementAndGet()
            return MockResponse()
              .setHeader("Content-Type", "text/html")
              .setBody(
                """<meta name="viewport" content="width=device-width,initial-scale=1">
          <style>html,body{margin:0;height:100%}button{position:fixed;inset:0;width:100%;height:100%;background:#217a39;color:white;border:0;font-size:24px}</style>
          <button onclick="fetch('/manual.m3u8')">Play test video</button>"""
              )
          }
        }
      server.start()
      val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
      val model = MainScreenViewModel()
      model.uiState.value =
        castingScreenState(ready = true, castId = "waiting-fixture", phase = CastPhase.Extracting)
      compose.setContent { CastorTheme { MainScreen(model, browser, "", {}) } }
      val request = ResolveRequest.newBuilder().addUrls(server.url("/page").toString()).build()
      try {
        val failure =
          withTimeout(40_000) { runCatching { browser.resolve(request) }.exceptionOrNull() }
        assertNotNull(failure)
        assertFalse(browser.active.value)
        assertNotNull(
          "Keep the browser available after reporting no playable stream",
          browser.page.value,
        )
        compose.runOnIdle {
          model.uiState.value =
            model.uiState.value.copy(
              sessions = emptyList(),
              selectedCastId = null,
              idlePhase = CastPhase.Failed,
              failure = failure!!.message,
            )
          assertEquals(server.url("/page").toString(), browser.page.value?.url)
        }
        compose.onNodeWithTag("page-browser").performScrollTo().assertExists()
        java.io
          .File(context.getExternalFilesDir(null), "page-player-retry-fixture.png")
          .outputStream()
          .use {
            InstrumentationRegistry.getInstrumentation()
              .uiAutomation
              .takeScreenshot()
              .compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it)
          }
        val location = IntArray(2)
        compose.runOnIdle { browser.view.getLocationOnScreen(location) }
        val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
        val now = android.os.SystemClock.uptimeMillis()
        for ((action, time) in
          listOf(MotionEvent.ACTION_DOWN to now, MotionEvent.ACTION_UP to now + 50)) {
          MotionEvent.obtain(
              now,
              time,
              action,
              (location[0] + 40).toFloat(),
              (location[1] + 40).toFloat(),
              0,
            )
            .let {
              automation.injectInputEvent(it, true)
              it.recycle()
            }
        }
        val result = withTimeout(10_000) { browser.resolve(request) }
        assertTrue(result.streamsList.any { it.stream.url.endsWith("/manual.m3u8") })
        assertEquals(
          "Retry must not reload the page and lose the user's interaction",
          1,
          loads.get(),
        )
        assertNull(browser.page.value)
        assertFalse(browser.active.value)
      } finally {
        withContext(Dispatchers.Main) { browser.close() }
        server.shutdown()
      }
    }

  @Test
  fun successfulResolutionReloadsTheSamePageOnTheNextCast() =
    runBlocking<Unit> {
      val context = InstrumentationRegistry.getInstrumentation().targetContext
      val loads = AtomicInteger()
      MockWebServer().use { server ->
        server.dispatcher =
          object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse =
              if (request.requestUrl?.encodedPath == "/page") {
                val visit = loads.incrementAndGet()
                MockResponse()
                  .setHeader("Content-Type", "text/html")
                  .setHeader("Cache-Control", "no-store")
                  .setBody("<script>fetch('/available-$visit.m3u8')</script>")
              } else {
                MockResponse()
                  .setHeader("Content-Type", "application/vnd.apple.mpegurl")
                  .setBody("#EXTM3U\n")
              }
          }
        server.start()
        val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
        val request = ResolveRequest.newBuilder().addUrls(server.url("/page").toString()).build()
        try {
          for (visit in 1..2) {
            val result = withTimeout(10_000) { browser.resolve(request) }
            assertEquals(
              "Each cast must load a fresh page after the previous one closed",
              visit,
              loads.get(),
            )
            assertEquals(1, result.streamsCount)
            assertTrue(result.getStreams(0).stream.url.endsWith("/available-$visit.m3u8"))
            assertNull(browser.page.value)
            assertFalse(browser.active.value)
          }
        } finally {
          withContext(Dispatchers.Main) { browser.close() }
        }
      }
    }

  @Test
  fun mainFrameFailureIsExplainedAndThePageCanBeDismissed() =
    runBlocking<Unit> {
      val context = InstrumentationRegistry.getInstrumentation().targetContext
      MockWebServer().use { server ->
        server.enqueue(MockResponse().setResponseCode(404).setBody("Page missing"))
        server.start()
        val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
        try {
          val request =
            ResolveRequest.newBuilder().addUrls(server.url("/missing").toString()).build()
          val error =
            withTimeout(10_000) { runCatching { browser.resolve(request) }.exceptionOrNull() }
          assertTrue(error?.message.orEmpty().contains("HTTP 404"))
          assertTrue(
            "Retained page: ${browser.page.value}",
            browser.page.value?.error.orEmpty().contains("HTTP 404"),
          )
          assertFalse(browser.active.value)
          withContext(Dispatchers.Main) { browser.dismissPage() }
          assertNull(browser.page.value)
        } finally {
          withContext(Dispatchers.Main) { browser.close() }
        }
      }
    }

  @Test
  fun failedPageFallsBackToTheNextRequestedPage() =
    runBlocking<Unit> {
      val context = InstrumentationRegistry.getInstrumentation().targetContext
      MockWebServer().use { server ->
        val fallbackRequested = CompletableDeferred<Unit>()
        server.dispatcher =
          object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) =
              when (request.path) {
                // The status arrives before the failed page's document can finish loading.
                "/missing" ->
                  MockResponse()
                    .setResponseCode(404)
                    .setHeader("Content-Type", "text/html")
                    .setBody("<script>fetch('/stale.m3u8')</script>")
                    .setBodyDelay(1, TimeUnit.SECONDS)
                "/available" -> {
                  fallbackRequested.complete(Unit)
                  MockResponse()
                    .setHeader("Content-Type", "text/html")
                    .setBody("<script>fetch('/available.m3u8')</script>")
                }
                "/available.m3u8", "/stale.m3u8" ->
                  MockResponse()
                    .setHeader("Content-Type", "application/vnd.apple.mpegurl")
                    .setBody("#EXTM3U\n")
                else -> MockResponse().setResponseCode(404)
              }
          }
        server.start()
        val browser = withContext(Dispatchers.Main) { BrowserResolver(context) }
        try {
          val request =
            ResolveRequest.newBuilder()
              .addUrls(server.url("/missing").toString())
              .addUrls(server.url("/available").toString())
              .build()
          val originalTab =
            withContext(Dispatchers.Main) {
              browser.prepare()
              checkNotNull(browser.view.session)
            }
          val result =
            withTimeout(15_000) {
              val resolving = async { browser.resolve(request) }
              fallbackRequested.await()
              withContext(Dispatchers.Main) {
                assertFalse(
                  "The failed tab must be closed when its replacement loads",
                  originalTab.isOpen,
                )
              }
              resolving.await()
            }
          assertEquals(
            listOf(server.url("/available.m3u8").toString()),
            result.streamsList.map { it.stream.url },
          )
          assertEquals(server.url("/available").toString(), result.getStreams(0).sourcePage)
          assertNull(browser.page.value)
        } finally {
          withContext(Dispatchers.Main) { browser.close() }
        }
      }
    }

  // Gecko can finish loading before its TextureView frame reaches the screen. Sample the same
  // point the test will tap, using the view's current position as Compose scrolls it into place.
  private fun waitForBrowserPixel(
    browser: BrowserResolver,
    origin: IntArray,
    dx: Int,
    dy: Int,
    color: Int,
  ): Bitmap {
    val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
    var painted: Bitmap? = null
    compose.waitUntil("The browser must paint the expected color at the tap target", 10_000) {
      compose.runOnUiThread { browser.view.getLocationOnScreen(origin) }
      val frame = automation.takeScreenshot() ?: return@waitUntil false
      val x = origin[0] + dx
      val y = origin[1] + dy
      if (x in 0 until frame.width && y in 0 until frame.height && frame.getPixel(x, y) == color) {
        painted = frame
        true
      } else {
        frame.recycle()
        false
      }
    }
    return checkNotNull(painted)
  }
}

// Taps where at() says until the page has reacted. When the app is busy between the press and its release, Gecko
// takes the tap for a long press, so only a tap delivered late is repeated: one in time must work.
private suspend fun browserTap(
  timeout: Long,
  reacted: () -> Boolean,
  at: () -> Pair<Float, Float>,
): Boolean {
  repeat(3) {
    val (x, y) = at()
    val inTime = browserTouchGesture(x, y) < 150
    val done = withTimeoutOrNull(timeout) {
      while (!reacted()) delay(100)
      true
    } == true
    if (done || inTime) return done
  }
  return false
}

// Returns how many milliseconds passed until the app had handled the whole gesture.
internal fun browserTouchGesture(x: Float, y: Float, dx: Float = 0f, dy: Float = 0f): Long {
  val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
  val began = android.os.SystemClock.uptimeMillis()
  val tap = dx == 0f && dy == 0f
  val steps = if (tap) listOf(0, 21) else (0..21).toList()
  var took = 0L
  for (step in steps) {
    val pointer =
      MotionEvent.PointerProperties().apply {
        id = 0
        toolType = MotionEvent.TOOL_TYPE_FINGER
      }
    val coordinates =
      MotionEvent.PointerCoords().apply {
        this.x = x + dx * minOf(step, 20) / 20f
        this.y = y + dy * minOf(step, 20) / 20f
        pressure = 1f
        size = 1f
      }
    val event =
      MotionEvent.obtain(
        began,
        android.os.SystemClock.uptimeMillis(),
        when (step) {
          0 -> MotionEvent.ACTION_DOWN
          21 -> MotionEvent.ACTION_UP
          else -> MotionEvent.ACTION_MOVE
        },
        1,
        arrayOf(pointer),
        arrayOf(coordinates),
        0,
        0,
        1f,
        1f,
        0,
        0,
        android.view.InputDevice.SOURCE_TOUCHSCREEN,
        0,
      )
    try {
      // Keep input timing independent of per-event delivery delays on a busy emulator.
      assertTrue(automation.injectInputEvent(event, step == steps.last()))
      took = android.os.SystemClock.uptimeMillis() - began
    } finally {
      event.recycle()
    }
    android.os.SystemClock.sleep(if (tap) 40 else 16)
  }
  return took
}
