package dev.krilinxito.tofu

// The paired devices on the phone, tokens included (ADR 0017). They are
// encrypted with a key that Android Keystore releases only after the user's
// fingerprint or screen-lock PIN, so locking Tofu is not just a curtain: until
// the user unlocks, nobody can read them, the page included.
//
// The key is an RSA pair. Saving encrypts with its public half, which needs no
// prompt, so pairing or renaming a device never asks for a fingerprint; only
// reading (decrypting) does. Each save seals the list with a new AES key and
// wraps that key for the RSA pair.

import android.app.KeyguardManager
import android.content.Context
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import android.util.Base64
import org.json.JSONObject
import java.io.File
import java.security.GeneralSecurityException
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.PublicKey
import java.security.spec.MGF1ParameterSpec
import java.security.spec.X509EncodedKeySpec
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.OAEPParameterSpec
import javax.crypto.spec.PSource

object Vault {
  private const val ALIAS = "tofu.vault"
  private const val FILE = "devices.vault"
  private const val RSA = "RSA/ECB/OAEPWithSHA-256AndMGF1Padding"
  private const val AES = "AES/GCM/NoPadding"
  /** Before Android 11 a key can't ask for "fingerprint or PIN" on each use, so
   * it opens for this many seconds after the user unlocks instead. */
  const val VALIDITY_SECONDS = 15

  // SHA-1 for MGF1 is what Android Keystore accepts on every version.
  private val OAEP = OAEPParameterSpec("SHA-256", "MGF1", MGF1ParameterSpec.SHA1, PSource.PSpecified.DEFAULT)

  /** The key is gone for good: the screen lock was removed, or (Android 11+)
   * a fingerprint was added. What it protected can't be read any more. */
  class Invalidated(cause: Throwable? = null) : Exception("invalidated", cause)

  // Not backed up, whatever the backup rules say.
  private fun file(c: Context) = File(c.noBackupFilesDir, FILE)

  /** The phone has a screen lock (PIN, pattern or password). */
  fun secure(c: Context): Boolean =
    (c.getSystemService(Context.KEYGUARD_SERVICE) as KeyguardManager).isDeviceSecure

  fun stored(c: Context) = file(c).exists()

  private fun keyStore() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

  /** Encrypts the list. Needs a screen lock, but no prompt. */
  fun save(c: Context, plain: String) {
    if (!secure(c)) throw IllegalStateException("no_lock")
    val aes = KeyGenerator.getInstance("AES").apply { init(256) }.generateKey()
    val gcm = Cipher.getInstance(AES).apply { init(Cipher.ENCRYPT_MODE, aes) }
    val data = gcm.doFinal(plain.toByteArray(Charsets.UTF_8))
    val rsa = Cipher.getInstance(RSA).apply { init(Cipher.ENCRYPT_MODE, publicKey(), OAEP) }
    val o = JSONObject()
      .put("v", 1)
      .put("key", b64(rsa.doFinal(aes.encoded)))
      .put("iv", b64(gcm.iv))
      .put("data", b64(data))
    val f = file(c)
    val tmp = File(f.parentFile, "$FILE.tmp")
    tmp.writeText(o.toString())
    if (!tmp.renameTo(f)) {
      f.delete()
      if (!tmp.renameTo(f)) throw java.io.IOException("can't write the vault")
    }
  }

  /** A cipher that decrypts the list's key once the user has unlocked: on
   * Android 11+ it goes in the prompt (CryptoObject); before, it is made
   * after the prompt. */
  fun cipher(): Cipher {
    val k = try {
      keyStore().getKey(ALIAS, null) as? PrivateKey
    } catch (e: GeneralSecurityException) {
      throw Invalidated(e)
    } ?: throw Invalidated()
    return try {
      Cipher.getInstance(RSA).apply { init(Cipher.DECRYPT_MODE, k, OAEP) }
    } catch (e: KeyPermanentlyInvalidatedException) {
      throw Invalidated(e)
    }
  }

  /** Decrypts the list with an unlocked cipher. */
  fun open(c: Context, rsa: Cipher): String {
    val o = try {
      JSONObject(file(c).readText())
    } catch (e: Exception) {
      throw Invalidated(e)
    }
    val key = rsa.doFinal(unb64(o.getString("key")))
    val gcm = Cipher.getInstance(AES).apply {
      init(Cipher.DECRYPT_MODE, javax.crypto.spec.SecretKeySpec(key, "AES"), GCMParameterSpec(128, unb64(o.getString("iv"))))
    }
    return String(gcm.doFinal(unb64(o.getString("data"))), Charsets.UTF_8)
  }

  /** Forgets the key and the list: the user pairs again. */
  fun reset(c: Context) {
    file(c).delete()
    try {
      keyStore().deleteEntry(ALIAS)
    } catch (_: Exception) {
    }
  }

  // Encrypting with the public half happens outside Keystore, which would
  // otherwise ask for the user's authentication for it too.
  private fun publicKey(): PublicKey {
    val ks = keyStore()
    val cert = ks.getCertificate(ALIAS) ?: run {
      generate()
      ks.getCertificate(ALIAS)
    }
    return KeyFactory.getInstance("RSA").generatePublic(X509EncodedKeySpec(cert.publicKey.encoded))
  }

  private fun generate() {
    val b = KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
      .setKeySize(2048)
      .setDigests(KeyProperties.DIGEST_SHA256)
      .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_RSA_OAEP)
      .setUserAuthenticationRequired(true)
    if (Build.VERSION.SDK_INT >= 30) {
      // Every use asks: a strong fingerprint, or the PIN. Adding a
      // fingerprint makes the key invalid (the default).
      b.setUserAuthenticationParameters(0, KeyProperties.AUTH_BIOMETRIC_STRONG or KeyProperties.AUTH_DEVICE_CREDENTIAL)
    } else {
      @Suppress("DEPRECATION")
      b.setUserAuthenticationValidityDurationSeconds(VALIDITY_SECONDS)
    }
    KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_RSA, "AndroidKeyStore").apply {
      initialize(b.build())
      generateKeyPair()
    }
  }

  private fun b64(b: ByteArray) = Base64.encodeToString(b, Base64.NO_WRAP)
  private fun unb64(s: String) = Base64.decode(s, Base64.NO_WRAP)
}
