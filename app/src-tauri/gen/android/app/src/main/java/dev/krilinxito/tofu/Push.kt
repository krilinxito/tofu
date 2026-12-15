package dev.krilinxito.tofu

// Notifications by push (DESIGN §14.2, ADR 0014). The ntfy app delivers them
// through UnifiedPush; they are encrypted for this phone, and shown here with
// Tofu's own name and icon. A tap opens the session.

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.graphics.BitmapFactory
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import app.tauri.plugin.JSObject
import org.json.JSONObject
import org.unifiedpush.android.connector.FailedReason
import org.unifiedpush.android.connector.PushService
import org.unifiedpush.android.connector.UnifiedPush
import org.unifiedpush.android.connector.data.PushEndpoint
import org.unifiedpush.android.connector.data.PushMessage

object Push {
  const val EXTRA_DEVICE = "tofu.device"
  const val EXTRA_SESSION = "tofu.session"
  const val EXTRA_SEQ = "tofu.seq"
  private const val PREFS = "tofu.push"
  private const val URGENT = "agents"
  private const val CALM = "finished"

  private fun prefs(c: Context) = c.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

  /** What the page needs to register this phone with its daemons. */
  fun state(c: Context): JSObject {
    val p = prefs(c)
    val o = JSObject()
    o.put("distributors", UnifiedPush.getDistributors(c).size)
    o.put("distributor", UnifiedPush.getAckDistributor(c) ?: "")
    o.put("endpoint", p.getString("endpoint", "") ?: "")
    o.put("key", p.getString("key", "") ?: "")
    o.put("auth", p.getString("auth", "") ?: "")
    o.put("failed", p.getString("failed", "") ?: "")
    o.put("name", Build.MODEL ?: "Phone")
    return o
  }

  fun saveEndpoint(c: Context, e: PushEndpoint) {
    prefs(c).edit()
      .putString("endpoint", e.url)
      .putString("key", e.pubKeySet?.pubKey ?: "")
      .putString("auth", e.pubKeySet?.auth ?: "")
      .remove("failed")
      .apply()
  }

  fun failed(c: Context, why: String) = prefs(c).edit().putString("failed", why).apply()

  fun forget(c: Context) = prefs(c).edit().clear().apply()

  private fun channels(c: Context) {
    if (Build.VERSION.SDK_INT < 26) return
    val nm = c.getSystemService(NotificationManager::class.java)
    nm.createNotificationChannel(NotificationChannel(URGENT, "Agents that need you", NotificationManager.IMPORTANCE_HIGH))
    nm.createNotificationChannel(NotificationChannel(CALM, "Finished work", NotificationManager.IMPORTANCE_DEFAULT))
  }

  /** The cat's face for what happened. */
  private fun face(kind: String) = when (kind) {
    "needs", "auth" -> R.drawable.cat_needs
    "error" -> R.drawable.cat_error
    "limit", "budget" -> R.drawable.cat_limit
    "test" -> R.drawable.cat_test
    else -> R.drawable.cat_done
  }

  /** Shows or takes away one session's notification. */
  fun show(c: Context, text: String) {
    val n = try { JSONObject(text) } catch (e: Exception) { return }
    val seq = n.optString("seq").ifEmpty { return }
    val nm = NotificationManagerCompat.from(c)
    if (n.optBoolean("clear")) {
      nm.cancel(seq, 1)
      return
    }
    channels(c)
    val urgent = n.optBoolean("urgent")
    val open = Intent(c, MainActivity::class.java).apply {
      flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP
      putExtra(EXTRA_DEVICE, n.optString("device"))
      putExtra(EXTRA_SESSION, n.optString("session"))
    }
    val tap = PendingIntent.getActivity(c, seq.hashCode(), open,
      PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
    val ignore = Intent(c, IgnoreReceiver::class.java).putExtra(EXTRA_SEQ, seq)
    val dismiss = PendingIntent.getBroadcast(c, seq.hashCode(), ignore,
      PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
    val body = n.optString("body")
    val b = NotificationCompat.Builder(c, if (urgent) URGENT else CALM)
      .setSmallIcon(R.drawable.ic_notify)
      .setColor(0xFF262322.toInt())
      .setLargeIcon(BitmapFactory.decodeResource(c.resources, face(n.optString("kind"))))
      .setContentTitle(n.optString("title", "Tofu"))
      .setContentText(body.lineSequence().firstOrNull() ?: "")
      .setStyle(NotificationCompat.BigTextStyle().bigText(body))
      .setPriority(if (urgent) NotificationCompat.PRIORITY_HIGH else NotificationCompat.PRIORITY_DEFAULT)
      .setCategory(NotificationCompat.CATEGORY_MESSAGE)
      .setAutoCancel(true)
      .setContentIntent(tap)
      .addAction(0, "Open", tap)
      .addAction(0, "Ignore", dismiss)
    try {
      nm.notify(seq, 1, b.build())
    } catch (e: SecurityException) {
      // Notifications are off for Tofu in Android's settings.
    }
  }
}

/** The Ignore button: the notification goes away; a new event brings a new one. */
class IgnoreReceiver : BroadcastReceiver() {
  override fun onReceive(c: Context, intent: Intent) {
    val seq = intent.getStringExtra(Push.EXTRA_SEQ) ?: return
    NotificationManagerCompat.from(c).cancel(seq, 1)
  }
}

/** Hears from the push distributor, even when Tofu isn't open. */
class PushServiceImpl : PushService() {
  override fun onNewEndpoint(endpoint: PushEndpoint, instance: String) {
    Push.saveEndpoint(this, endpoint)
    TofuPlugin.changed(this)
  }

  override fun onMessage(message: PushMessage, instance: String) {
    // Only what was encrypted for this phone: nobody else can write it.
    if (!message.decrypted) return
    Push.show(this, String(message.content, Charsets.UTF_8))
  }

  override fun onRegistrationFailed(reason: FailedReason, instance: String) {
    Push.failed(this, reason.name)
    TofuPlugin.changed(this)
  }

  override fun onUnregistered(instance: String) {
    Push.forget(this)
    TofuPlugin.changed(this)
  }
}
