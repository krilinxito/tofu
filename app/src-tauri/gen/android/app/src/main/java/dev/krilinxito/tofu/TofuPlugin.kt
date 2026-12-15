package dev.krilinxito.tofu

// What the page can ask of the phone (ADR 0014): notifications by push, and
// which session a tapped notification opens.

import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.webkit.WebView
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat
import app.tauri.annotation.Command
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin
import org.unifiedpush.android.connector.UnifiedPush

@TauriPlugin
class TofuPlugin(private val activity: Activity) : Plugin(activity) {
  private var pending: JSObject? = null

  companion object {
    private var current: TofuPlugin? = null

    /** The endpoint changed: the page registers it again. */
    fun changed(c: Context) {
      val p = current ?: return
      p.activity.runOnUiThread { p.trigger("push", Push.state(c)) }
    }
  }

  override fun load(webView: WebView) {
    super.load(webView)
    current = this
    pending = opened(activity.intent)
  }

  private fun opened(intent: Intent?): JSObject? {
    val session = intent?.getStringExtra(Push.EXTRA_SESSION) ?: return null
    if (session.isEmpty()) return null
    val o = JSObject()
    o.put("device", intent.getStringExtra(Push.EXTRA_DEVICE) ?: "")
    o.put("session", session)
    intent.removeExtra(Push.EXTRA_SESSION)
    return o
  }

  override fun onNewIntent(intent: Intent) {
    val o = opened(intent) ?: return
    trigger("open", o)
  }

  /** The session a notification opened the app with, once. */
  @Command
  fun opened(invoke: Invoke) {
    val o = pending ?: JSObject()
    pending = null
    invoke.resolve(o)
  }

  @Command
  fun state(invoke: Invoke) {
    invoke.resolve(Push.state(activity))
  }

  /** Registers with the push distributor (the ntfy app). The endpoint comes
   * later, as a "push" event. */
  @Command
  fun enable(invoke: Invoke) {
    if (Build.VERSION.SDK_INT >= 33 &&
      ContextCompat.checkSelfPermission(activity, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
      ActivityCompat.requestPermissions(activity, arrayOf(Manifest.permission.POST_NOTIFICATIONS), 7)
    }
    if (UnifiedPush.getDistributors(activity).isEmpty()) {
      invoke.resolve(Push.state(activity))
      return
    }
    UnifiedPush.tryUseCurrentOrDefaultDistributor(activity) { ok ->
      if (ok) UnifiedPush.register(activity, "default", "Tofu", null)
      invoke.resolve(Push.state(activity))
    }
  }

  @Command
  fun disable(invoke: Invoke) {
    UnifiedPush.unregister(activity, "default")
    Push.forget(activity)
    invoke.resolve(Push.state(activity))
  }
}
