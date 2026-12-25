package com.muratoreware.castorandroid

import android.app.ActivityManager
import android.content.ClipData
import android.content.ContentUris
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.os.ParcelFileDescriptor
import android.os.Process
import android.os.SystemClock
import android.provider.DocumentsContract
import android.provider.MediaStore
import android.util.Log
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.RequiresApi
import androidx.core.content.FileProvider
import com.muratoreware.castorandroid.ui.main.CastOptions
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.io.Writer
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import kotlin.concurrent.thread

// Debug mode: while it is on, what Castor logs goes to a text file the user can find and send.
// Android lets an app read only its own processes' log, so no other app's lines reach the file. The engine's lines
// are written straight from its output, so a phone that drops app log lines still keeps them.
// Each run of Castor the user opens, and each time debug mode is turned on, writes a file of its own, named for the
// Castor that wrote it and when: a log sent is of one run and says which Castor it was. Earlier files are kept.
// The log offered for sending is the last one that recorded a cast, a search for TVs or a crash: Castor opened again
// only to send a log would otherwise offer its own file, which holds nothing of what went wrong.
internal object DebugLog {
  const val ENGINE_TAG = "CastorEngine"

  // What the user and the app did to casts and to the engine, so a log says who stopped what.
  const val APP_TAG = "CastorApp"
  private const val TAG = "CastorDebug"
  // Android 10 and later: Download/Castor, which every file manager shows and no permission is needed for.
  private val folder = "${Environment.DIRECTORY_DOWNLOADS}/Castor/"
  // Past this size the file starts over, keeping the latest lines without filling the phone.
  private const val LIMIT = 32L * 1024 * 1024
  // How long sending a log waits for Android to know its size, which takes it well under a second.
  private const val SIZE_WAIT_MS = 2000L

  // Opening and closing the file take this lock, so they happen one after the other.
  private val files = Any()
  // Whether this run of Castor has begun its log: a screen opened again in the same run keeps writing the same file.
  // Guarded by files.
  private var begun = false

  // The open file, its writer and the reader of Android's log; all guarded by this object.
  private var stream: FileOutputStream? = null
  private var out: Writer? = null
  private var logcat: java.lang.Process? = null
  private var current: LogFile? = null
  // Castor, for remembering the file to send; and the file of this run that recorded what a log is sent for.
  private var app: Context? = null
  private var used: LogFile? = null
  private var header = ""
  private var written = 0L

  // A log file: as other apps read it once Castor lets them, and where the user finds it.
  data class LogFile(val uri: Uri, val location: String)

  // Runs once, as Castor's main process starts. The log itself begins with the run's first screen or cast.
  fun start() {
    val previous = Thread.getDefaultUncaughtExceptionHandler()
    Thread.setDefaultUncaughtExceptionHandler { thread, error ->
      crash(thread, error)
      previous?.uncaughtException(thread, error)
    }
  }

  // The first screen or cast of this run of Castor begins its log in a new file; the later ones keep writing it.
  // A run Android starts for an update alone writes none.
  fun begin(context: Context) {
    val app = context.applicationContext
    thread(name = "castor-debug-open") {
      synchronized(files) {
        if (begun) return@synchronized
        begun = true
        if (enabled(app)) open(app)
      }
    }
  }

  fun enabled(context: Context): Boolean = CastOptions(context).debugMode()

  // Turning it on starts a new file; turning it off keeps the file for sending. It waits for the file, so it is
  // called away from the main thread.
  fun enable(context: Context, on: Boolean) {
    val app = context.applicationContext
    CastOptions(app).debugMode(on)
    synchronized(files) {
      begun = true
      close()
      if (on) open(app)
    }
  }

  // A line of the engine's output. The engine runs only for casts and pairings, so its log is the one to send.
  fun engine(line: String) =
    synchronized(this) {
      write("${prefix('I', ENGINE_TAG)}$line\n", flush = true)
      remember(now = false)
    }

  // The user searched for TVs: this run's log is the one to send, though nothing was cast.
  fun searched() = synchronized(this) { remember(now = false) }

  // Where the user finds the latest log; null while there is none. It asks Android's storage, so not on the main
  // thread.
  fun location(context: Context): String? = latest(context)?.location

  // The latest log as other apps can read it once Castor lets them; null while there is none. It waits for Android's
  // storage, so not on the main thread.
  fun uri(context: Context): Uri? {
    val written = synchronized(this) { settle(context) }
    val file = latest(context) ?: return null
    if (written != null && written.uri == file.uri) awaitSize(context, file.uri)
    return file.uri
  }

  // Holds this object's lock. Android tells other apps the size a file had when it was last closed: the log Castor
  // still writes is told as 0 bytes, which a share sheet shows and an app may take for an empty file. So it is closed,
  // and written on from its end. It returns the file closed, null where none was.
  private fun settle(context: Context): LogFile? {
    val open = out ?: return null
    val file = current ?: return null
    try {
      open.flush()
      if (Build.VERSION.SDK_INT < 29) return null
      open.close()
      val next =
        ParcelFileDescriptor.AutoCloseOutputStream(
          context.contentResolver.openFileDescriptor(file.uri, "wa") ?: error("Android did not open ${file.uri}")
        )
      stream = next
      out = next.bufferedWriter()
      return file
    } catch (error: Exception) {
      // The file was removed or the storage is full, as when a line cannot be written.
      Log.w(TAG, "The debug log could not be made ready to send", error)
      close()
      return null
    }
  }

  // Android notes a closed file's size a moment later, on a thread of its own.
  private fun awaitSize(context: Context, uri: Uri) {
    val until = SystemClock.elapsedRealtime() + SIZE_WAIT_MS
    while (size(context, uri) == 0L && SystemClock.elapsedRealtime() < until) Thread.sleep(50)
  }

  private fun size(context: Context, uri: Uri): Long? =
    runCatching {
        context.contentResolver.query(uri, arrayOf(MediaStore.MediaColumns.SIZE), null, null, null)?.use {
          if (it.moveToFirst()) it.getLong(0) else null
        }
      }
      .getOrNull()

  // The share sheet that sends the latest log, or null while there is none.
  fun share(context: Context): Intent? = uri(context)?.let(::send)

  // The share sheet that sends a log, the latest or one the user picked.
  fun send(uri: Uri): Intent {
    val send =
      Intent(Intent.ACTION_SEND)
        .setType("text/plain")
        .putExtra(Intent.EXTRA_STREAM, uri)
        .putExtra(Intent.EXTRA_SUBJECT, "Castor debug log")
        .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        .apply { clipData = ClipData.newRawUri("castor-debug", uri) }
    return Intent.createChooser(send, null)
  }

  // Where the system's file browser opens to show the logs, or null where it cannot show them: on Android 9 without
  // shared storage they are in Castor's private files.
  fun folder(context: Context): Uri? {
    val path =
      if (Build.VERSION.SDK_INT >= 29) folder.trimEnd('/')
      else {
        @Suppress("DEPRECATION") val shared = Environment.getExternalStorageDirectory()
        val logs = logsFolder(context)
        if (!logs.startsWith(shared)) return null
        logs.relativeTo(shared).path
      }
    return DocumentsContract.buildDocumentUri("com.android.externalstorage.documents", "primary:$path")
  }

  // The log to send: the last one that recorded a cast, a search for TVs or a crash while it is still there; else the
  // file this run writes; else the newest one Castor wrote.
  private fun latest(context: Context): LogFile? =
    logToSend(
      CastOptions(context).debugLogToSend()?.let { (uri, location) -> LogFile(Uri.parse(uri), location) },
      { kept(context, it) },
      synchronized(this) { current },
    ) {
      if (Build.VERSION.SDK_INT >= 29) find(context)
      else newestLog(logsFolder(context).listFiles())?.let { LogFile(shared(context, it), it.path) }
    }

  // Whether a log is still there: the user may have removed it.
  private fun kept(context: Context, file: LogFile): Boolean =
    if (Build.VERSION.SDK_INT >= 29)
      runCatching {
          context.contentResolver.query(file.uri, arrayOf(MediaStore.MediaColumns._ID), null, null, null)?.use {
            it.moveToFirst()
          } == true
        }
        .getOrDefault(false)
    else File(file.location).isFile

  // Holds this object's lock. The file this run writes becomes the log to send; as Castor dies of a crash, at once.
  private fun remember(now: Boolean) {
    val file = current ?: return
    val app = app ?: return
    if (used === file) return
    used = file
    runCatching { CastOptions(app).debugLogToSend(file.uri.toString(), file.location, now) }
      .onFailure { Log.w(TAG, "The debug log to send could not be remembered", it) }
  }

  private fun open(context: Context) {
    try {
      val name = logName(context.packageManager.getPackageInfo(context.packageName, 0).versionName.orEmpty(), Date())
      val file: LogFile
      val output =
        if (Build.VERSION.SDK_INT >= 29) {
          file = create(context, name)
          ParcelFileDescriptor.AutoCloseOutputStream(
            context.contentResolver.openFileDescriptor(file.uri, "w") ?: error("Android did not open ${file.uri}")
          )
        } else {
          val target = File(logsFolder(context).apply { mkdirs() }, name)
          file = LogFile(shared(context, target), target.path)
          FileOutputStream(target)
        }
      // From when this process started, so what happened before debug mode was turned on is kept too.
      val started = System.currentTimeMillis() - (SystemClock.elapsedRealtime() - Process.getStartElapsedRealtime())
      val child =
        ProcessBuilder(
            "logcat",
            "-v",
            "threadtime",
            "-T",
            String.format(Locale.ROOT, "%d.%03d", started / 1000, started % 1000),
            // The engine's lines are written straight from its output.
            "$ENGINE_TAG:S",
            "*:V",
          )
          .redirectErrorStream(true)
          .start()
      synchronized(this) {
        stream = output
        out = output.bufferedWriter()
        written = 0
        logcat = child
        current = file
        app = context.applicationContext
        header = header(context, started)
        write(header, flush = true)
      }
      thread(name = "castor-debug-log", isDaemon = true) {
        try {
          child.inputStream.bufferedReader().use { reader ->
            while (true) {
              val line = reader.readLine() ?: break
              synchronized(this) { if (logcat === child) write("$line\n", flush = !reader.ready()) }
            }
          }
        } catch (_: IOException) {
          // The reader closes when debug mode is turned off.
        }
      }
    } catch (error: Exception) {
      Log.w(TAG, "The debug log could not be opened", error)
      close()
    }
  }

  private fun close() =
    synchronized(this) {
      logcat?.destroy()
      logcat = null
      runCatching { out?.close() }
      out = null
      stream = null
      current = null
    }

  // Runs on the thread that failed, before Android ends Castor: the log keeps why.
  private fun crash(thread: Thread, error: Throwable) {
    runCatching {
      synchronized(this) {
        write(
          "${prefix('E', "CastorCrash")}Castor stopped on an error in thread ${thread.name}\n${error.stackTraceToString()}\n",
          flush = true,
        )
        remember(now = true)
      }
    }
  }

  // Holds this object's lock.
  private fun write(text: String, flush: Boolean) {
    val out = out ?: return
    try {
      if (written + text.length > LIMIT) {
        out.flush()
        stream?.channel?.truncate(0)
        written = 0
        val note = "Earlier lines were removed: the log reached ${LIMIT / (1024 * 1024)} MB.\n"
        out.write(header + note)
        written += header.length + note.length
      }
      out.write(text)
      written += text.length
      if (flush) out.flush()
    } catch (error: IOException) {
      // The file was removed or the storage is full: debug mode stops writing until it is turned on again.
      Log.w(TAG, "The debug log could not be written", error)
      close()
    }
  }

  // The start of a line as Android's log writes it, for lines Castor writes itself.
  private fun prefix(level: Char, tag: String): String =
    String.format(
      Locale.ROOT,
      "%s %5d %5d %c %s: ",
      SimpleDateFormat("MM-dd HH:mm:ss.SSS", Locale.ROOT).format(Date()),
      Process.myPid(),
      Process.myTid(),
      level,
      tag,
    )

  // This Castor, the phone and its Android, at the top of each run's lines.
  private fun header(context: Context, started: Long): String {
    val time = SimpleDateFormat("yyyy-MM-dd HH:mm:ss Z", Locale.ROOT)
    val app = context.packageManager.getPackageInfo(context.packageName, 0)
    val memory =
      ActivityManager.MemoryInfo().also { context.getSystemService(ActivityManager::class.java).getMemoryInfo(it) }
    val chip =
      if (Build.VERSION.SDK_INT >= 31) "${Build.SOC_MANUFACTURER} ${Build.SOC_MODEL}"
      else "${Build.HARDWARE} (${Build.BOARD})"
    val encoders =
      runCatching {
          hardwareCodecEncoders()
            .filter { codec -> codec.supportedTypes.any { it.startsWith("video/") } }
            .joinToString { it.name }
            .ifEmpty { "none" }
        }
        .getOrDefault("unknown")
    return """
      |
      |===== Castor debug log =====
      |castor-android: ${app.versionName} (versionCode ${app.longVersionCode}), ${BuildConfig.BUILD_TYPE} build, ${context.packageName}
      |Installed:      ${time.format(Date(app.lastUpdateTime))}
      |Written from:   ${time.format(Date())}
      |Castor opened:  ${time.format(Date(started))}, lines below start there
      |Device:         ${Build.MANUFACTURER} ${Build.MODEL} (${Build.DEVICE})
      |Chip:           $chip, ${Runtime.getRuntime().availableProcessors()} cores, ${Build.SUPPORTED_ABIS.joinToString()}
      |Memory:         ${memory.totalMem / (1024 * 1024)} MB
      |Video encoders: $encoders
      |Android:        ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT}), security patch ${Build.VERSION.SECURITY_PATCH}
      |Build:          ${Build.FINGERPRINT}
      |============================
      |
      """
      .trimMargin()
  }

  // The newest log in Download/Castor. Android 10 and later only show an app the files it made itself, so any log
  // found here is Castor's own.
  @RequiresApi(29)
  private fun find(context: Context): LogFile? {
    val collection = MediaStore.Downloads.EXTERNAL_CONTENT_URI
    context.contentResolver
      .query(
        collection,
        arrayOf(MediaStore.MediaColumns._ID, MediaStore.MediaColumns.DISPLAY_NAME),
        "${MediaStore.MediaColumns.RELATIVE_PATH}=? AND ${MediaStore.MediaColumns.DISPLAY_NAME} LIKE ?",
        arrayOf(folder, "castor-debug%"),
        "${MediaStore.MediaColumns._ID} DESC",
      )
      ?.use { cursor ->
        if (cursor.moveToFirst())
          return LogFile(ContentUris.withAppendedId(collection, cursor.getLong(0)), folder + cursor.getString(1))
      }
    return null
  }

  // A new log in Download/Castor, and the name Android gave it: another file of that name makes it add a number.
  @RequiresApi(29)
  private fun create(context: Context, name: String): LogFile {
    val uri =
      context.contentResolver.insert(
        MediaStore.Downloads.EXTERNAL_CONTENT_URI,
        ContentValues().apply {
          put(MediaStore.MediaColumns.DISPLAY_NAME, name)
          put(MediaStore.MediaColumns.MIME_TYPE, "text/plain")
          put(MediaStore.MediaColumns.RELATIVE_PATH, folder)
        },
      ) ?: error("Android did not create the debug log in $folder")
    val given =
      context.contentResolver.query(uri, arrayOf(MediaStore.MediaColumns.DISPLAY_NAME), null, null, null)?.use {
        if (it.moveToFirst()) it.getString(0) else null
      }
    return LogFile(uri, folder + (given ?: name))
  }

  // Android 9: the app's own folder on the shared storage, which file managers still show there.
  private fun logsFolder(context: Context) = File(context.getExternalFilesDir(null) ?: context.filesDir, "logs")

  private fun shared(context: Context, file: File): Uri =
    FileProvider.getUriForFile(context, "${context.packageName}.logs", file)
}

// A log's file name: the Castor that wrote it, then when it began, so one Castor's logs sort by time.
internal fun logName(version: String, at: Date, zone: TimeZone = TimeZone.getDefault()): String {
  val time = SimpleDateFormat("yyyyMMdd-HHmmss", Locale.ROOT).apply { timeZone = zone }.format(at)
  val castor = version.replace(Regex("[^A-Za-z0-9._-]"), "_").ifEmpty { "unknown" }
  return "castor-debug-$castor-$time.txt"
}

// The newest of the logs Castor wrote in a folder, or null where there is none.
internal fun newestLog(files: Array<File>?): File? =
  files
    ?.filter { it.isFile && it.name.startsWith("castor-debug") && it.name.endsWith(".txt") }
    ?.maxWithOrNull(compareBy<File>({ it.lastModified() }, { it.name }))

// The log the debug screen offers to send: the last one that recorded a cast, a search for TVs or a crash, while it is
// still there; else the one this run writes; else the newest one.
internal fun <T> logToSend(used: T?, kept: (T) -> Boolean, current: T?, newest: () -> T?): T? =
  used?.takeIf(kept) ?: current ?: newest()

// The system's file browser, opened where the logs are for the user to pick one.
internal class OpenLog(private val folder: Uri?) : ActivityResultContracts.OpenDocument() {
  override fun createIntent(context: Context, input: Array<String>): Intent =
    super.createIntent(context, input).apply { folder?.let { putExtra(DocumentsContract.EXTRA_INITIAL_URI, it) } }
}
