package dev.krilinxito.tofu

// What the page can ask of the phone (ADR 0014): notifications by push,
// which session a tapped notification opens, the paired devices locked
// behind the fingerprint or PIN (ADR 0017, Vault.kt), and updates (ADR 0020).

import android.Manifest
import android.app.Activity
import android.app.KeyguardManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.security.keystore.UserNotAuthenticatedException
import android.webkit.WebView
import androidx.activity.result.ActivityResult
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_STRONG
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_WEAK
import androidx.biometric.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import androidx.biometric.BiometricPrompt
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import app.tauri.annotation.ActivityCallback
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

  // The vault (Vault.kt). Every answer is {status}: ok, cancelled, no_lock
  // (the phone has no screen lock), invalidated (the key is gone; the list was
  // forgotten) or failed (with a message).

  private fun answer(status: String, message: String = ""): JSObject {
    val o = JSObject()
    o.put("status", status)
    o.put("message", message)
    return o
  }

  @Command
  fun vaultStatus(invoke: Invoke) {
    val o = JSObject()
    o.put("secure", Vault.secure(activity))
    o.put("stored", Vault.stored(activity))
    invoke.resolve(o)
  }

  /** Encrypts the paired devices; no prompt. */
  @Command
  fun vaultSave(invoke: Invoke) {
    val data = invoke.getArgs().getString("data", null)
    if (data == null) {
      invoke.resolve(answer("failed", "nothing to save"))
      return
    }
    // Off the UI thread: the first save makes the RSA key, which takes a moment.
    saver.execute {
      try {
        Vault.save(activity, data)
        invoke.resolve(answer("ok"))
      } catch (e: IllegalStateException) {
        invoke.resolve(answer("no_lock"))
      } catch (e: Exception) {
        invoke.resolve(answer("failed", e.toString()))
      }
    }
  }

  // One at a time, in order: the last save wins.
  private val saver = java.util.concurrent.Executors.newSingleThreadExecutor()

  // Updates (ADR 0020, Updates.kt).

  /** {current, release}: this app's version and GitHub's newest release (JSON). */
  @Command
  fun updateInfo(invoke: Invoke) {
    updates.execute {
      try {
        val o = JSObject()
        o.put("current", Updates.current(activity))
        o.put("release", Updates.latest())
        invoke.resolve(o)
      } catch (e: Exception) {
        invoke.reject("Can't reach GitHub: ${e.message ?: e}")
      }
    }
  }

  /** Opens a release's APK in the browser; nothing but this repository's. */
  @Command
  fun openUpdate(invoke: Invoke) {
    val url = invoke.getArgs().getString("url", null) ?: ""
    if (!Updates.allowed(url)) {
      invoke.reject("not a Tofu release")
      return
    }
    try {
      Updates.open(activity, url)
      invoke.resolve()
    } catch (e: Exception) {
      invoke.reject("No app can open the download: ${e.message ?: e}")
    }
  }

  private val updates = java.util.concurrent.Executors.newSingleThreadExecutor()

  /** Asks for the fingerprint or PIN and answers with the paired devices
   * ({status: ok, devices: JSON}). Nothing stored: no prompt, no devices. */
  @Command
  fun vaultUnlock(invoke: Invoke) {
    if (!Vault.secure(activity)) return invoke.resolve(answer("no_lock"))
    if (!Vault.stored(activity)) return invoke.resolve(answer("ok").put("devices", "[]"))
    activity.runOnUiThread {
      if (Build.VERSION.SDK_INT >= 30) {
        val cipher = try {
          Vault.cipher()
        } catch (e: Vault.Invalidated) {
          Vault.reset(activity)
          return@runOnUiThread invoke.resolve(answer("invalidated"))
        }
        prompt("Unlock Tofu", BiometricPrompt.CryptoObject(cipher)) { r, status, msg ->
          if (r == null) invoke.resolve(answer(status, msg)) else openWith(invoke) { r.cryptoObject?.cipher ?: cipher }
        }
      } else {
        // The key opens for a few seconds after any unlock (Vault.kt).
        prompt("Unlock Tofu", null) { r, status, msg ->
          if (r == null) invoke.resolve(answer(status, msg)) else openWith(invoke, askPin = true) { Vault.cipher() }
        }
      }
    }
  }

  private fun openWith(invoke: Invoke, askPin: Boolean = false, cipher: () -> javax.crypto.Cipher) {
    try {
      invoke.resolve(answer("ok").put("devices", Vault.open(activity, cipher())))
    } catch (e: Vault.Invalidated) {
      Vault.reset(activity)
      invoke.resolve(answer("invalidated"))
    } catch (e: UserNotAuthenticatedException) {
      // Before Android 11 a weak biometric (most face unlocks) passes the
      // prompt but doesn't open the key: ask for the PIN instead.
      val km = activity.getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager
      @Suppress("DEPRECATION")
      val intent = if (askPin) km.createConfirmDeviceCredentialIntent("Unlock Tofu", "Enter your phone's PIN") else null
      if (intent == null) invoke.resolve(answer("failed", "Android didn't accept the unlock. Try again with your PIN."))
      else startActivityForResult(invoke, intent, "pinDone")
    } catch (e: Exception) {
      invoke.resolve(answer("failed", e.toString()))
    }
  }

  @ActivityCallback
  fun pinDone(invoke: Invoke, result: ActivityResult) {
    if (result.resultCode != Activity.RESULT_OK) return invoke.resolve(answer("cancelled"))
    openWith(invoke) { Vault.cipher() }
  }

  /** Asks for the fingerprint or PIN before something sensitive is shown
   * (the pairing code). */
  @Command
  fun vaultConfirm(invoke: Invoke) {
    if (!Vault.secure(activity)) return invoke.resolve(answer("no_lock"))
    activity.runOnUiThread {
      prompt("Show the pairing code", null) { _, status, msg -> invoke.resolve(answer(status, msg)) }
    }
  }

  /** Forgets the paired devices and the key: the user pairs again. */
  @Command
  fun vaultReset(invoke: Invoke) {
    Vault.reset(activity)
    invoke.resolve(answer("ok"))
  }

  private fun prompt(
    title: String,
    crypto: BiometricPrompt.CryptoObject?,
    done: (BiometricPrompt.AuthenticationResult?, String, String) -> Unit,
  ) {
    val act = activity as FragmentActivity
    val p = BiometricPrompt(act, ContextCompat.getMainExecutor(act), object : BiometricPrompt.AuthenticationCallback() {
      override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) = done(result, "ok", "")

      override fun onAuthenticationError(code: Int, msg: CharSequence) = done(
        null,
        when (code) {
          BiometricPrompt.ERROR_USER_CANCELED, BiometricPrompt.ERROR_NEGATIVE_BUTTON,
          BiometricPrompt.ERROR_CANCELED, BiometricPrompt.ERROR_TIMEOUT -> "cancelled"
          BiometricPrompt.ERROR_NO_DEVICE_CREDENTIAL -> "no_lock"
          else -> "failed"
        },
        msg.toString(),
      )
      // A finger that didn't match: the prompt stays up for another try.
    })
    // Fingerprint, or the phone's PIN. Android 11 is the first that can tie
    // "strong fingerprint or PIN" to a key; before, androidx only supports
    // "any biometric or PIN" with a key that opens for a few seconds.
    val allowed = if (Build.VERSION.SDK_INT >= 30) BIOMETRIC_STRONG or DEVICE_CREDENTIAL else BIOMETRIC_WEAK or DEVICE_CREDENTIAL
    val info = BiometricPrompt.PromptInfo.Builder()
      .setTitle(title)
      .setSubtitle("Fingerprint or your phone's PIN")
      .setAllowedAuthenticators(allowed)
      .build()
    if (crypto == null) p.authenticate(info) else p.authenticate(info, crypto)
  }
}
