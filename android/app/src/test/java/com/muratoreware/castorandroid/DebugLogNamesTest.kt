package com.muratoreware.castorandroid

import java.io.File
import java.nio.file.Files
import java.util.Date
import java.util.TimeZone
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class DebugLogNamesTest {
  private val utc = TimeZone.getTimeZone("UTC")
  // 2026-12-11 17:12:30 UTC.
  private val began = Date(1_797_009_150_000)

  @Test
  fun aLogIsNamedForTheCastorThatWroteItThenWhenItBegan() {
    assertEquals("castor-debug-2.4.0-test.48-20261211-171230.txt", logName("2.4.0-test.48", began, utc))
  }

  @Test
  fun aVersionNamesNoFolderAndNoneNamesItUnknown() {
    assertEquals("castor-debug-2.4_0_beta-20261211-171230.txt", logName("2.4/0 beta", began, utc))
    assertEquals("castor-debug-unknown-20261211-171230.txt", logName("", began, utc))
  }

  @Test
  fun theLatestLogIsTheLastOneWrittenAmongCastorsLogs() {
    val folder = Files.createTempDirectory("logs").toFile()
    try {
      File(folder, "castor-debug-2.4.0-test.48-20261211-171230.txt").apply {
        writeText("older")
        setLastModified(1_000_000)
      }
      val newer =
        File(folder, "castor-debug-2.4.0-test.47-20261211-181230.txt").apply {
          writeText("newer")
          setLastModified(2_000_000)
        }
      File(folder, "notes.txt").apply {
        writeText("not a log")
        setLastModified(3_000_000)
      }
      assertEquals(newer, newestLog(folder.listFiles()))
      assertNull(newestLog(emptyArray()))
      assertNull(newestLog(null))
    } finally {
      folder.deleteRecursively()
    }
  }

  @Test
  fun aRunOpenedOnlyToSendALogOffersTheLastLogThatRecordedACast() {
    // Castor opened again to send the log of a cast: this run's own file has nothing in it yet.
    assertEquals("cast", logToSend(used = "cast", kept = { true }, current = "opened") { "opened" })
  }

  @Test
  fun aRunThatCastsOffersItsOwnLog() {
    assertEquals("opened", logToSend(used = "opened", kept = { true }, current = "opened") { "opened" })
  }

  @Test
  fun aLogThatIsGoneLeavesThisRunsLogOrElseTheNewest() {
    assertEquals("opened", logToSend(used = "removed", kept = { false }, current = "opened") { "newest" })
    assertEquals("newest", logToSend(used = "removed", kept = { false }, current = null) { "newest" })
    assertEquals("newest", logToSend<String>(used = null, kept = { true }, current = null) { "newest" })
    assertNull(logToSend<String>(used = null, kept = { true }, current = null) { null })
  }
}
