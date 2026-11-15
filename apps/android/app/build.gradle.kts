// The Dringg Phone Android app (single activity, Jetpack Compose).
import java.util.Properties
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

// Release signing: read from the git-ignored apps/android/keystore.properties (storeFile, storePassword, keyAlias,
// keyPassword; storeFile relative to apps/android). Without that file the release APK is built UNSIGNED and cannot be
// installed. The keystore and this file are the owner's: every update must be signed with the same key.
val keystoreProps: Properties? = rootProject.file("keystore.properties").takeIf { it.exists() }?.let { f ->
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
        versionCode = 1
        versionName = "0.1.0"
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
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
        }
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            buildConfigField("boolean", "DEMO_MODE", "false")
            buildConfigField("boolean", "NULL_AUDIO", "false")
            signingConfig = signingConfigs.findByName("release")
            if (keystoreProps == null) logger.warn("dringg: no apps/android/keystore.properties, the release APK will be UNSIGNED")
        }
    }

    buildFeatures {
        compose = true
        buildConfig = true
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

    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.androidx.core.ktx)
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

    androidTestImplementation(libs.junit4)
    androidTestImplementation(libs.androidx.test.core)
    androidTestImplementation(libs.androidx.test.runner)
    androidTestImplementation(libs.androidx.test.rules)
    androidTestImplementation(libs.androidx.test.ext.junit)
    androidTestImplementation(libs.compose.ui.test.junit4)
    androidTestImplementation(libs.androidx.test.espresso.core) // API 37 fix, see libs.versions.toml
    debugImplementation(libs.compose.ui.test.manifest)
}
