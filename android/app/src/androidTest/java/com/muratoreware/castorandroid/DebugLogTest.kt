package com.muratoreware.castorandroid

import android.os.Build
import android.provider.OpenableColumns
import android.util.Log
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import android.net.Uri
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class DebugLogTest {
  private val context = InstrumentationRegistry.getInstrumentation().targetContext
  private var before = false

  @Before
  fun remember() {
    before = DebugLog.enabled(context)
  }

  @After
  fun restore() {
    DebugLog.enable(context, before)
  }

  private fun log(): String {
    val uri = DebugLog.uri(context)
    assertNotNull("No debug log was written", uri)
    return read(uri!!)
  }

  private fun read(uri: Uri): String =
    context.contentResolver.openInputStream(uri)!!.use { it.readBytes().decodeToString() }

  @Test
  fun keepsThePhoneCastorsLinesAndTheEngineInAFileTheUserCanFind() {
    Log.i("CastorTest", "before debug mode")
    DebugLog.enable(context, true)
    val marker = "debug-log-${System.nanoTime()}"
    // As the service hands on each line of the engine's output.
    Log.i(DebugLog.ENGINE_TAG, "engine $marker")
    DebugLog.engine("engine $marker")
    Log.i(DeviceDiscovery.LOG_TAG, "chromecast announced $marker")
    Log.i("CastorTest", "app $marker")

    val deadline = System.currentTimeMillis() + 10_000
    var text = log()
    while (!text.contains("app $marker") && System.currentTimeMillis() < deadline) {
      Thread.sleep(200)
      text = log()
    }

    if (Build.VERSION.SDK_INT >= 29)
      assertTrue(DebugLog.location(context)!!, DebugLog.location(context)!!.startsWith("Download/Castor/castor-debug"))
    assertTrue(text, text.contains("===== Castor debug log ====="))
    assertTrue(text, text.contains("Device:         ${Build.MANUFACTURER} ${Build.MODEL}"))
    assertTrue(text, text.contains("Android:        ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})"))
    // Lines logged before debug mode was turned on, in the same run of Castor, are kept too.
    assertTrue(text, text.contains("I CastorTest: before debug mode"))
    assertTrue(text, text.contains("I CastorTest: app $marker"))
    assertTrue(text, text.contains("I ${DeviceDiscovery.LOG_TAG}: chromecast announced $marker"))
    // The engine's lines are written once, straight from its output.
    assertEquals(text, 1, Regex("I ${DebugLog.ENGINE_TAG}: engine $marker").findAll(text).count())
  }

  @Test
  fun turningItOnAgainStartsANewFileAndKeepsTheOldOne() {
    DebugLog.enable(context, true)
    DebugLog.engine("old line")
    val first = DebugLog.uri(context)!!
    DebugLog.enable(context, false)
    DebugLog.engine("written while off")
    assertTrue(read(first).contains("old line"))
    assertFalse(read(first).contains("written while off"))

    DebugLog.enable(context, true)
    // A cast in the new file makes it the log to send.
    DebugLog.engine("new line")
    val second = DebugLog.uri(context)!!
    assertNotEquals("Turning debug mode on again kept writing the same file", first, second)
    assertFalse(read(second).contains("old line"))
    // The earlier file stays, for the user to pick and send.
    assertTrue(read(first).contains("old line"))
    assertNotNull(DebugLog.share(context))
  }

  // The log is sent while Castor still writes it: other apps read its size from Android, which said 0 bytes.
  @Test
  fun aLogIsSentWithItsSizeWhileItIsStillWritten() {
    DebugLog.enable(context, true)
    DebugLog.engine("first line")
    val uri = DebugLog.uri(context)!!
    val text = read(uri)
    val told =
      context.contentResolver.query(uri, arrayOf(OpenableColumns.SIZE), null, null, null)!!.use {
        assertTrue(it.moveToFirst())
        it.getLong(0)
      }
    assertTrue("Android tells other apps the log has $told bytes: $text", told >= text.indexOf("first line"))
    DebugLog.engine("second line")
    val later = read(DebugLog.uri(context)!!)
    assertTrue(later, later.contains("first line") && later.contains("second line"))
  }

  @Test
  fun eachLogSaysInItsNameAndFirstLineWhichCastorWroteIt() {
    DebugLog.enable(context, true)
    val app = context.packageManager.getPackageInfo(context.packageName, 0)
    val text = log()
    val heading = text.lines().dropWhile { !it.startsWith("=====") }.drop(1).first()
    assertEquals(
      text,
      "castor-android: ${app.versionName} (versionCode ${app.longVersionCode}), ${BuildConfig.BUILD_TYPE} build, ${context.packageName}",
      heading,
    )
    val name = DebugLog.location(context)!!.substringAfterLast('/')
    assertTrue(name, name.startsWith("castor-debug-${app.versionName}-"))
  }
}
