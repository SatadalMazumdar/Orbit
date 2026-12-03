// SPDX-License-Identifier: GPL-3.0-or-later
import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.android)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
}

// Release signing, never from the repo (no keystore or password is checked in). First match wins:
//   1. environment: ORBIT_KEYSTORE (path), ORBIT_KEYSTORE_PASSWORD, ORBIT_KEY_ALIAS, ORBIT_KEY_PASSWORD
//   2. Gradle properties (-P or ~/.gradle/gradle.properties): orbitKeystore, orbitKeystorePassword, orbitKeyAlias,
//      orbitKeyPassword
//   3. ~/.orbit-signing/keystore.properties (storeFile, storePassword, keyAlias, keyPassword), outside the repo
// The Play bundle may use its own upload key: ORBIT_PLAY_KEYSTORE… / orbitPlayKeystore… (same names with PLAY / Play),
// else the same key as the GitHub build. Without a complete key the release builds unsigned (sign it later, e.g.
// apksigner / jarsigner); build.sh refuses to publish an unsigned GitHub APK.
fun signingValues(prefix: String, propPrefix: String): Map<String, String?> {
    fun pick(env: String, prop: String) = System.getenv(env)?.takeIf { it.isNotBlank() } ?: (findProperty(prop) as String?)?.takeIf { it.isNotBlank() }
    return mapOf(
        "storeFile" to pick("${prefix}KEYSTORE", "${propPrefix}Keystore"),
        "storePassword" to pick("${prefix}KEYSTORE_PASSWORD", "${propPrefix}KeystorePassword"),
        "keyAlias" to pick("${prefix}KEY_ALIAS", "${propPrefix}KeyAlias"),
        "keyPassword" to pick("${prefix}KEY_PASSWORD", "${propPrefix}KeyPassword"),
    )
}
val homeSigning: Map<String, String?> = Properties().run {
    val f = File(System.getProperty("user.home"), ".orbit-signing/keystore.properties")
    if (f.isFile) f.inputStream().use { load(it) }
    listOf("storeFile", "storePassword", "keyAlias", "keyPassword").associateWith { getProperty(it) }
}
fun Map<String, String?>.complete() = values.all { !it.isNullOrBlank() } && file(this["storeFile"]!!).isFile
val githubSigning = listOf(signingValues("ORBIT_", "orbit"), homeSigning).firstOrNull { it.complete() }
val playSigning = signingValues("ORBIT_PLAY_", "orbitPlay").takeIf { it.complete() } ?: githubSigning

android {
    namespace = "dev.orbit.app"
    compileSdk = 36
    defaultConfig {
        applicationId = "dev.orbit"
        minSdk = 26
        targetSdk = 35
        versionCode = rootProject.extra["orbitVersionCode"] as Int
        versionName = rootProject.extra["orbitVersionName"] as String
    }
    signingConfigs {
        fun make(name: String, v: Map<String, String?>?) {
            if (v == null) return
            create(name) {
                storeFile = file(v["storeFile"]!!)
                storePassword = v["storePassword"]
                keyAlias = v["keyAlias"]
                keyPassword = v["keyPassword"]
            }
        }
        make("github", githubSigning)
        make("play", playSigning)
    }
    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = null // set per flavor below; unsigned when no key is configured
        }
    }
    // Two distributions, one applicationId (one Orbit per phone: both run the same phone host, port and background
    // service, so two installs side by side would fight; moving between them is an uninstall + install).
    //   github: the APK attached to GitHub releases, installed by hand (Orbit doesn't update itself).
    //   play:   the Google Play bundle (src/play/AndroidManifest.xml keeps REQUEST_INSTALL_PACKAGES out even if a
    //           library brings it in).
    flavorDimensions += "distribution"
    productFlavors {
        create("github") {
            dimension = "distribution"
        }
        create("play") {
            dimension = "distribution"
        }
    }
    productFlavors.configureEach {
        val cfg = signingConfigs.findByName(name)
        if (cfg != null) signingConfig = cfg
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    // Size: the app is English-only, so libraries' other translations are dropped (resources.arsc), and so are
    // license / version / Kotlin-builtins files nothing reads at runtime and the Play-only dependency metadata block.
    androidResources { localeFilters += listOf("en") }
    packaging {
        resources.excludes += listOf("META-INF/*.version", "META-INF/**/LICENSE*", "META-INF/**/NOTICE*", "kotlin/**", "DebugProbesKt.bin")
    }
    dependenciesInfo { includeInApk = false; includeInBundle = false }
    // What's new: one releases.json shared with the PC dashboard (agent/web/ui/src/lib/guide.ts).
    sourceSets["main"].assets.srcDir("../../agent/web/ui/src/lib/shared")
    buildFeatures {
        compose = true
        buildConfig = true // BuildConfig.DEBUG gates the debug-only demo hook (src/debug), dead code in release
    }
}

kotlin { jvmToolchain(17) }

dependencies {
    implementation(project(":shared"))
    implementation(libs.core.ktx)
    implementation(libs.activity.compose)
    implementation(platform(libs.compose.bom))
    implementation(libs.compose.ui)
    implementation(libs.compose.ui.graphics)
    implementation(libs.compose.foundation)
    implementation(libs.compose.material3)
    implementation(libs.compose.ui.tooling.preview)
    debugImplementation(libs.compose.ui.tooling)
    implementation(libs.lifecycle.runtime.compose)
    implementation(libs.lifecycle.viewmodel.compose)
    implementation(libs.lifecycle.process)
    implementation(libs.glance.appwidget)
    implementation(libs.glance.material3)
    implementation(libs.work.runtime.ktx)
    implementation(libs.datastore.preferences)
    implementation(libs.coroutines.play.services)
    implementation(libs.code.scanner)
    implementation(libs.play.services.location)
    implementation(libs.biometric)
    implementation(libs.fragment.ktx)
    testImplementation(kotlin("test"))
}
