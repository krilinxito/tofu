package dev.krilinxito.tofu

// Updates of the Android app (ADR 0020). The phone reads the newest GitHub
// release of Tofu and, if it has a newer APK, the user downloads it in the
// browser; Android installs it only if it is signed with the same key as the
// app already installed. The page decides what is newer (web/src/lib/update.ts);
// this only fetches one fixed address and opens downloads of this repository.

import android.content.Context
import android.content.Intent
import android.net.Uri
import java.net.HttpURLConnection
import java.net.URL

object Updates {
  private const val LATEST = "https://api.github.com/repos/krilinxito/tofu/releases/latest"
  private const val DOWNLOADS = "https://github.com/krilinxito/tofu/releases/download/"
  private const val MAX_BYTES = 1 shl 20

  /** The installed version, e.g. 0.14.0. */
  fun current(c: Context): String =
    c.packageManager.getPackageInfo(c.packageName, 0).versionName ?: ""

  /** The newest release, as GitHub describes it (JSON). Blocks: call it off
   * the UI thread. */
  fun latest(): String {
    val conn = URL(LATEST).openConnection() as HttpURLConnection
    conn.connectTimeout = 10_000
    conn.readTimeout = 10_000
    conn.instanceFollowRedirects = false
    conn.setRequestProperty("Accept", "application/vnd.github+json")
    conn.setRequestProperty("User-Agent", "Tofu")
    try {
      if (conn.responseCode != 200) throw IllegalStateException("GitHub answered ${conn.responseCode}")
      conn.inputStream.use { s ->
        val bytes = s.readNBytesCompat(MAX_BYTES + 1)
        if (bytes.size > MAX_BYTES) throw IllegalStateException("GitHub's answer is too big")
        return String(bytes, Charsets.UTF_8)
      }
    } finally {
      conn.disconnect()
    }
  }

  /** Only an APK among this repository's release downloads. */
  fun allowed(url: String): Boolean =
    url.startsWith(DOWNLOADS) && url.endsWith(".apk") && !url.contains("..") && Uri.parse(url).host == "github.com"

  /** Opens the download in the browser, which hands the APK to Android's installer. */
  fun open(c: Context, url: String) {
    val i = Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    c.startActivity(i)
  }

  private fun java.io.InputStream.readNBytesCompat(limit: Int): ByteArray {
    val out = java.io.ByteArrayOutputStream()
    val buf = ByteArray(8192)
    while (out.size() < limit) {
      val n = read(buf, 0, minOf(buf.size, limit - out.size()))
      if (n < 0) break
      out.write(buf, 0, n)
    }
    return out.toByteArray()
  }
}
