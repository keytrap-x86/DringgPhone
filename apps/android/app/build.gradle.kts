// The Dringg Phone Android app (single activity, Jetpack Compose).
import java.util.Properties
import groovy.json.JsonSlurper
import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
}

// Debug builds only: start on the scripted demo engine (no native library needed). Release builds never contain it.
val demoMode: Boolean = providers.gradleProperty("dringg.demo").map { it.trim() == "true" }.getOrElse(false)
// Debug builds only: the engine uses the null sound device (headless emulators). Never the default, never in release;
// instrumented tests pass nullAudio explicitly instead.
val nullAudio: Boolean = providers.gradleProperty("dringg.nullAudio").map { it.trim() == "true" }.getOrElse(false)
// Exercise release shrinking on the development identity without accessing a distribution signing key.
val localRelease = providers.gradleProperty("dringg.localRelease").map { it.trim() == "true" }.getOrElse(false)
val releaseSmoke = providers.gradleProperty("dringg.releaseSmoke").map { it.trim() == "true" }.getOrElse(false)
require(!releaseSmoke || localRelease) { "dringg.releaseSmoke requires dringg.localRelease=true" }
// FCM is an explicit build option; ordinary builds contain no Google runtime dependency.
val fcmEnabled = providers.gradleProperty("dringg.fcm").map { it.trim() == "true" }.getOrElse(false)
// Match the binding's native ABIs so dependency libraries cannot advertise unsupported architectures.
val dringgAbis = (providers.gradleProperty("dringg.abis").orNull ?: "arm64-v8a")
    .split(',').map { it.trim() }.filter { it.isNotEmpty() }
val pushGatewayDomain = providers.gradleProperty("dringg.pushGatewayDomain").orElse("phone.dringg.com:5061").get()
val pushGatewayApiUrl = providers.gradleProperty("dringg.pushGatewayUrl").orElse("https://phone.dringg.com").get()
require(pushGatewayApiUrl.isEmpty() || pushGatewayApiUrl.matches(Regex("https://[A-Za-z0-9.-]+(:[0-9]{1,5})?"))) {
    "dringg.pushGatewayUrl must be an HTTPS origin without credentials, paths or query parameters"
}
require(pushGatewayDomain.isEmpty() || pushGatewayDomain.matches(Regex("[A-Za-z0-9.-]+(:[0-9]{1,5})?"))) {
    "dringg.pushGatewayDomain must be a SIP hostname with optional port"
}
val firebaseConfiguration: Map<*, *>? = if (fcmEnabled) {
    val configurationFile = providers.gradleProperty("dringg.firebaseConfig").orNull?.let(::file) ?: file("google-services.json")
    require(configurationFile.isFile) { "FCM builds require app/google-services.json or -Pdringg.firebaseConfig=/path/to/google-services.json" }
    JsonSlurper().parse(configurationFile) as? Map<*, *> ?: error("Invalid Firebase client configuration")
} else null

fun firebaseResources(packageName: String): Map<String, String> {
    val configuration = firebaseConfiguration ?: return emptyMap()
    val project = configuration["project_info"] as? Map<*, *> ?: error("Missing Firebase project information")
    val client = (configuration["client"] as? List<*>)?.filterIsInstance<Map<*, *>>()?.firstOrNull { candidate ->
        val info = candidate["client_info"] as? Map<*, *>
        (info?.get("android_client_info") as? Map<*, *>)?.get("package_name") == packageName
    } ?: error("Firebase configuration has no Android client for $packageName")
    val info = client["client_info"] as Map<*, *>
    val apiKey = (client["api_key"] as? List<*>)?.filterIsInstance<Map<*, *>>()?.firstOrNull()?.get("current_key") as? String
        ?: error("Missing Firebase client API key")
    return mapOf(
        "google_app_id" to (info["mobilesdk_app_id"] as? String ?: error("Missing Firebase app ID")),
        "gcm_defaultSenderId" to (project["project_number"]?.toString() ?: error("Missing Firebase sender ID")),
        "google_api_key" to apiKey,
        "project_id" to (project["project_id"] as? String ?: error("Missing Firebase project ID")),
    )
}

// Release signing: read from the git-ignored apps/android/keystore.properties (storeFile, storePassword, keyAlias,
// keyPassword; storeFile relative to apps/android). Without that file the release APK is built UNSIGNED and cannot be
// installed. The keystore and this file are the owner's: every update must be signed with the same key.
val keystoreProps: Properties? = rootProject.file("keystore.properties").takeIf { !localRelease && it.exists() }?.let { f ->
    val p = Properties()
    f.inputStream().use { stream -> p.load(stream) }
    p
}

android {
    namespace = "org.dringg.phone"
    compileSdk = 37

    defaultConfig {
        applicationId = "org.dringg.phone"
        minSdk = 26
        targetSdk = 37
        versionCode = 10
        versionName = "0.3.0"
        ndk { abiFilters += dringgAbis }
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        buildConfigField("boolean", "FCM_ENABLED", fcmEnabled.toString())
        buildConfigField("String", "PUSH_GATEWAY_SIP_DOMAIN", "\"$pushGatewayDomain\"")
        buildConfigField("String", "PUSH_GATEWAY_API_URL", "\"$pushGatewayApiUrl\"")
    }

    signingConfigs {
        keystoreProps?.let { p ->
            create("release") {
                storeFile = rootProject.file(p.getProperty("storeFile"))
                storePassword = p.getProperty("storePassword")
                keyAlias = p.getProperty("keyAlias")
                keyPassword = p.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        debug {
            applicationIdSuffix = ".dev"
            versionNameSuffix = "-dev"
            buildConfigField("boolean", "DEMO_MODE", demoMode.toString())
            buildConfigField("boolean", "NULL_AUDIO", nullAudio.toString())
            firebaseResources("org.dringg.phone.dev").forEach { (name, value) -> resValue("string", name, value) }
        }
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            buildConfigField("boolean", "DEMO_MODE", "false")
            buildConfigField("boolean", "NULL_AUDIO", "false")
            firebaseResources(if (localRelease) "org.dringg.phone.dev" else "org.dringg.phone").forEach { (name, value) -> resValue("string", name, value) }
            if (localRelease) {
                applicationIdSuffix = if (releaseSmoke) ".smoke" else ".dev"
                versionNameSuffix = "-local"
                signingConfig = signingConfigs.getByName("debug")
            } else {
                signingConfig = signingConfigs.findByName("release")
                if (keystoreProps == null) logger.warn("dringg: no apps/android/keystore.properties, the release APK will be UNSIGNED")
            }
        }
    }

    buildFeatures {
        compose = true
        buildConfig = true
        resValues = fcmEnabled
    }

    sourceSets {
        getByName("main").kotlin.directories += if (fcmEnabled) "src/fcm/kotlin" else "src/noFcm/kotlin"
        if (fcmEnabled) {
            getByName("debug").manifest.srcFile("src/fcm/AndroidManifest.xml")
            getByName("release").manifest.srcFile("src/fcm/AndroidManifest.xml")
            getByName("androidTest").kotlin.directories += "src/fcmAndroidTest/kotlin"
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    testOptions {
        unitTests.isReturnDefaultValues = true
    }

    lint {
        abortOnError = true
        checkDependencies = false
        // Newer AndroidX releases than the pinned ones are not an error: pins move deliberately.
        disable += setOf("GradleDependency", "NewerVersionAvailable", "AndroidGradlePluginVersion")
    }

    packaging {
        resources.excludes += setOf("/META-INF/{AL2.0,LGPL2.1}", "/META-INF/LICENSE*")
    }

    androidResources {
        // Only the languages the app itself translates; drops the libraries' other translations from the APK.
        // Keep in sync with res/xml/locales_config.xml when adding a language.
        localeFilters += listOf("en", "fr")
    }
}

kotlin {
    compilerOptions {
        jvmTarget.set(JvmTarget.JVM_17)
    }
}

dependencies {
    implementation(project(":core-logic"))
    implementation(project(":dringg"))
    if (fcmEnabled) implementation("com.google.firebase:firebase-messaging:26.0.2")

    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.core.telecom)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.compose.ui)
    implementation(libs.compose.foundation)
    implementation(libs.compose.material3)
    implementation(libs.compose.material.icons.core)
    implementation(libs.compose.ui.tooling.preview)

    testImplementation(libs.junit4)
    testImplementation(libs.kotlinx.coroutines.test)
    // Exercise the actual strict hosted HTTP JSON parser on the JVM, where android.jar supplies stubs only.
    testImplementation(libs.json.test)

    androidTestImplementation(libs.junit4)
    androidTestImplementation(libs.androidx.test.core)
    androidTestImplementation(libs.androidx.test.runner)
    androidTestImplementation(libs.androidx.test.rules)
    androidTestImplementation(libs.androidx.test.ext.junit)
    androidTestImplementation(libs.compose.ui.test.junit4)
    androidTestImplementation(libs.androidx.test.espresso.core) // API 37 fix, see libs.versions.toml
    debugImplementation(libs.compose.ui.test.manifest)
}
