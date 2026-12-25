package com.muratoreware.castorandroid

import android.annotation.SuppressLint
import android.content.Context
import java.io.File
import java.net.InetAddress
import java.net.ServerSocket
import java.security.MessageDigest
import java.util.concurrent.ConcurrentLinkedQueue
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.*
import org.json.JSONObject
import org.mozilla.geckoview.*

// One runtime per app process. Closing a page or service never destroys extension storage.
internal class BrowserEngine private constructor(private val context: Context) {
  val runtime =
    GeckoRuntime.create(
      context,
      GeckoRuntimeSettings.Builder().remoteDebuggingEnabled(false).configFilePath("").build(),
    )
  // Main-frame HTTP failures reported by the capture extension: tab id, URL and status.
  val pageErrors = mutableSetOf<(Int, String, Int) -> Unit>()
  private val setupSessions = mutableSetOf<GeckoSession>()
  private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
  private var startup: Deferred<WebExtension>? = null

  private val setupTabs =
    object : WebExtension.TabDelegate {
      override fun onNewTab(
        source: WebExtension,
        details: WebExtension.CreateTabDetails,
      ): GeckoResult<GeckoSession>? {
        val base = source.metaData?.baseUrl ?: return null
        if (source.id !in blockers || details.url?.startsWith(base) != true) return null
        // AdGuard awaits tabs.create before installing its default filters. GeckoView queues that
        // request indefinitely without a TabDelegate. Only the add-on's own pages may open here.
        val session = GeckoSession()
        setupSessions += session
        session.navigationDelegate =
          object : GeckoSession.NavigationDelegate {
            override fun onLoadRequest(
              session: GeckoSession,
              request: GeckoSession.NavigationDelegate.LoadRequest,
            ) =
              GeckoResult.fromValue(
                if (request.uri.startsWith(base)) AllowOrDeny.ALLOW else AllowOrDeny.DENY
              )
          }
        session.progressDelegate =
          object : GeckoSession.ProgressDelegate {
            private var addonPage = false

            override fun onPageStart(session: GeckoSession, url: String) {
              addonPage = url.startsWith(base)
            }

            override fun onPageStop(session: GeckoSession, success: Boolean) {
              // The first stop can belong to the session's initial about:blank; closing then
              // aborted the add-on's own page before it loaded on a CI emulator.
              if (!addonPage) return
              setupSessions.remove(session)
              session.close()
            }
          }
        // The controller opens the returned session itself; it must still be unopened here.
        return GeckoResult.fromValue(session)
      }
    }

  init {
    runtime.webExtensionController.setPromptDelegate(
      object : WebExtensionController.PromptDelegate {
        override fun onInstallPromptRequest(
          extension: WebExtension,
          permissions: Array<String>,
          origins: Array<String>,
          dataCollectionPermissions: Array<String>,
        ) =
          GeckoResult.fromValue(
            WebExtension.PermissionPromptResponse(extension.id in blockers, false, false)
          )
      }
    )
  }

  // Main thread only. A failed startup is retried by the next caller instead of staying cached.
  fun ready(): Deferred<WebExtension> =
    startup
      ?: scope
        .async { start() }
        .also { started ->
          startup = started
          started.invokeOnCompletion { if (it != null && startup === started) startup = null }
        }

  @androidx.annotation.OptIn(ExperimentalGeckoViewApi::class)
  private suspend fun start(): WebExtension {
    // Gecko cuts any script that runs for 20 s. On a slow phone uBlock can need longer to compile
    // its lists, and it holds every page request until they are loaded: cut halfway, it never lets
    // them go and no page opens until the app restarts.
    GeckoPreferenceController.setGeckoPref(
        SCRIPT_LIMIT,
        SCRIPT_LIMIT_SECONDS,
        GeckoPreferenceController.PREF_BRANCH_DEFAULT,
      )
      // It succeeds without a value, which await() reports as a failure.
      .map { true }
      .await()
    val controller = runtime.webExtensionController
    val installed = controller.list().await().associateBy { it.id }
    for ((id, bundle) in blockers) {
      val current = installed[id]
      // Installed extensions keep their storage; a newer pinned package from an app update
      // replaces older code, while filter lists keep updating through each extension.
      val extension =
        if (current == null || newerVersion(bundle.version, current.metaData.version))
          install(bundle)
        else current
      extension.setTabDelegate(setupTabs)
      // Enable both sources: a previous user/app disable must not leave an unprotected page.
      controller.enable(extension, WebExtensionController.EnableSource.USER).await()
      controller.enable(extension, WebExtensionController.EnableSource.APP).await()
    }
    val enabled = controller.list().await().associateBy { it.id }
    check(blockers.keys.all { enabled[it]?.metaData?.disabledFlags == 0 }) {
      "Both uBlock Origin and AdGuard must be enabled before opening a page"
    }
    if (!awaitFiltering(60_000)) {
      throw java.io.IOException(
        "uBlock Origin and AdGuard did not start filtering. Close the page and try again."
      )
    }
    val capture =
      controller
        .ensureBuiltIn("resource://android/assets/castor-browser/", "capture@castor.android")
        .await()
    capture.setMessageDelegate(
      object : WebExtension.MessageDelegate {
        override fun onMessage(
          nativeApp: String,
          message: Any,
          sender: WebExtension.MessageSender,
        ): GeckoResult<Any>? {
          if (
            sender.environmentType == WebExtension.MessageSender.ENV_TYPE_EXTENSION &&
              sender.webExtension.id == capture.id &&
              message is JSONObject
          ) {
            val tab = message.optInt("tabId", -1)
            val url = message.optString("url")
            val status = message.optInt("status")
            if (url.length <= 8192 && BrowserResolver.isHttp(url) && status in 400..599)
              pageErrors.toList().forEach { it(tab, url, status) }
          }
          return null
        }
      },
      "castor_network",
    )
    return capture
  }

  private suspend fun install(bundle: Bundle): WebExtension {
    val file = File(context.cacheDir, bundle.file)
    try {
      withContext(Dispatchers.IO) {
        val bytes = context.assets.open("extensions/${bundle.file}").use { it.readBytes() }
        val digest =
          MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
        check(digest == bundle.sha256) { "The bundled ad blocker failed its integrity check" }
        file.writeBytes(bytes)
      }
      return runtime.webExtensionController
        .install(android.net.Uri.fromFile(file).toString())
        .await()
    } finally {
      // Gecko keeps its own copy in the profile; the staging file is not needed afterwards.
      withContext(NonCancellable + Dispatchers.IO) { file.delete() }
    }
  }

  // Enabled is not filtering: an extension may still be loading its rules. The loopback probe
  // checks several shared rules because filter updates can retire an individual rule.
  internal suspend fun awaitFiltering(timeoutMillis: Long): Boolean =
    withContext(Dispatchers.Main) {
      val probe = withContext(Dispatchers.IO) { BlockerProbe() }
      try {
        var attempt = 0
        withTimeoutOrNull(timeoutMillis) {
          while (true) {
            val prefix = "/${++attempt}"
            probe.requests.clear()
            // A fresh session per attempt: Android may have killed the previous content process.
            val session = GeckoSession().apply { open(runtime) }
            val ran =
              try {
                session.setActive(true)
                session.loadUri(probe.url(prefix + BlockerProbe.PAGE))
                withTimeoutOrNull(10_000) {
                  while (prefix + BlockerProbe.CONTROL !in probe.requests) delay(100)
                }
              } finally {
                session.close()
              }
            if (ran != null && BlockerProbe.SCRIPTS.any { prefix + it !in probe.requests }) {
              break
            }
            delay(250)
          }
        } != null
      } finally {
        withContext(NonCancellable + Dispatchers.IO) { probe.close() }
      }
    }

  // How long Gecko takes to answer, in milliseconds and at most limit. The blockers run on its main thread, which
  // every page request goes through: while one of them reloads its lists, no page gets anything.
  @androidx.annotation.OptIn(ExperimentalGeckoViewApi::class)
  internal suspend fun answerTime(limit: Long): Long {
    val asked = android.os.SystemClock.elapsedRealtime()
    withTimeoutOrNull(limit) {
      withContext(Dispatchers.Main) { GeckoPreferenceController.getGeckoPref(SCRIPT_LIMIT).await() }
    }
    return android.os.SystemClock.elapsedRealtime() - asked
  }

  data class Bundle(val file: String, val sha256: String, val version: String)

  companion object {
    internal const val AD_PROBE_SCRIPT = "/ad/ad_common.js"
    internal const val SCRIPT_LIMIT = "dom.max_script_run_time"
    internal const val SCRIPT_LIMIT_SECONDS = 300

    val blockers =
      linkedMapOf(
        "uBlock0@raymondhill.net" to
          Bundle(
            "ublock-origin.xpi",
            "8e2ab7a53250b3543318fe5bf98c5017333296b5d24d6070add67142818d10fe",
            "1.78.2",
          ),
        "adguardadblocker@adguard.com" to
          Bundle(
            "adguard.xpi",
            "eb983b76f34a9947cbb34db41cf2f41e98f2cd7b7ee0cff7e6f8da8a67b4354a",
            "5.6.4.15",
          ),
      )
    // Holds only the application context, which lives as long as the process.
    @SuppressLint("StaticFieldLeak") private var instance: BrowserEngine? = null

    fun get(context: Context): BrowserEngine =
      instance ?: BrowserEngine(context.applicationContext).also { instance = it }

    // Numeric dotted versions only; anything else keeps the installed extension.
    internal fun newerVersion(bundled: String, installed: String?): Boolean {
      val next = bundled.split('.').map { it.toIntOrNull() ?: return false }
      val current = installed?.split('.')?.map { it.toIntOrNull() ?: return false } ?: return true
      for (i in 0 until maxOf(next.size, current.size)) {
        val difference = next.getOrElse(i) { 0 } - current.getOrElse(i) { 0 }
        if (difference != 0) return difference > 0
      }
      return false
    }
  }
}

// A loopback page for the startup filtering check: it records which paths Gecko requested.
private class BlockerProbe : AutoCloseable {
  val requests = ConcurrentLinkedQueue<String>()
  // Android's getLoopbackAddress() is ::1; the probe URL names the IPv4 loopback.
  private val server = ServerSocket(0, 8, InetAddress.getByName("127.0.0.1"))
  private val worker =
    Thread {
        while (!server.isClosed) {
          runCatching {
            server.accept().use { socket ->
              socket.soTimeout = 5000
              val reader = socket.getInputStream().bufferedReader()
              val line = reader.readLine().orEmpty()
              // Drain the headers so closing the socket cannot reset the connection mid-response.
              do {
                val header = reader.readLine()
              } while (!header.isNullOrEmpty())
              val path = line.split(' ').getOrNull(1).orEmpty().substringBefore('?')
              requests += path
              val prefix = path.removeSuffix(PAGE)
              val page = path.endsWith(PAGE) && prefix.matches(ATTEMPT_PREFIX)
              val body =
                if (page) {
                  SCRIPTS.joinToString("") { "<script src='$prefix$it'></script>" } +
                    "<script>fetch('$prefix$CONTROL')</script>"
                } else ""
              val bytes = body.toByteArray()
              socket
                .getOutputStream()
                .write(
                  ("HTTP/1.1 200 OK\r\nContent-Type: ${if (page) "text/html" else "application/javascript"}\r\n" +
                      "Cache-Control: no-store\r\nContent-Length: ${bytes.size}\r\nConnection: close\r\n\r\n")
                    .toByteArray() + bytes
                )
            }
          }
        }
      }
      .apply {
        isDaemon = true
        start()
      }

  fun url(path: String) = "http://127.0.0.1:${server.localPort}$path"

  override fun close() {
    server.close()
    worker.join(1000)
  }

  companion object {
    const val PAGE = "/castor-probe"
    const val CONTROL = "/castor-probe-control"
    val SCRIPTS = listOf(BrowserEngine.AD_PROBE_SCRIPT, "/common/ad.js", "/js/dfp.js")
    private val ATTEMPT_PREFIX = Regex("/[0-9]+")
  }
}

internal suspend fun <T : Any> GeckoResult<T>.await(): T =
  suspendCancellableCoroutine { continuation ->
    accept(
      {
        if (continuation.isActive) {
          if (it != null) continuation.resume(it)
          else
            continuation.resumeWithException(java.io.IOException("The browser returned no result"))
        }
      },
      {
        if (continuation.isActive)
          continuation.resumeWithException(
            it ?: java.io.IOException("The browser operation failed")
          )
      },
    )
  }
