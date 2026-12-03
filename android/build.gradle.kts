// SPDX-License-Identifier: GPL-3.0-or-later
plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.android.library) apply false
    alias(libs.plugins.kotlin.android) apply false
    alias(libs.plugins.kotlin.compose) apply false
    alias(libs.plugins.kotlin.serialization) apply false
}

// Release identity, used by :app. `-PorbitVersion=2.4.0` sets versionName and
// versionCode = major·10000 + minor·100 + patch. Without it: the checked-in version (a dev build).
val orbitVersionProp = (findProperty("orbitVersion") as String?)?.trim().orEmpty()
extra["orbitVersionName"] = orbitVersionProp.ifEmpty { "2.0.0" }
extra["orbitVersionCode"] = if (orbitVersionProp.isEmpty()) 2 else {
    val p = Regex("""(\d{1,3})\.(\d{1,2})\.(\d{1,2})""").matchEntire(orbitVersionProp)?.groupValues
        ?: throw GradleException("orbitVersion must be major.minor.patch (minor, patch < 100): $orbitVersionProp")
    p[1].toInt() * 10000 + p[2].toInt() * 100 + p[3].toInt()
}
