# R8 is off for release builds (build.gradle.kts, ADR 0014): it broke ML Kit
# inside the barcode scanner. If it is turned back on, Tauri's plugins and
# Tofu's own plugin are found and read by reflection and must be kept:
-keepattributes *Annotation*, Signature, InnerClasses, EnclosingMethod
-keep class app.tauri.** { *; }
-keep class com.fasterxml.jackson.** { *; }
-dontwarn com.fasterxml.jackson.**
-keep class dev.krilinxito.tofu.** { *; }
