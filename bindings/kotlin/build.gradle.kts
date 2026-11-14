// Kotlin binding over the DringgPhone core C ABI (core/include/dringg/dringg.h).
//
// The module is built from apps/android (settings.gradle.kts includes it as ":dringg").
// Two layers:
//   src/main/kotlin  the public Kotlin API (DringgEngine, value types, sealed Event) over the internal NativeBridge interface
//   jni/             the hand-written C++ JNI shim (one file per area), compiled ONLY with -Pdringg.native=true
//
// With dringg.native=false (the default until the core is built for Android) the module still compiles and its JVM unit
// tests run against a fake NativeBridge. What the native build expects is written down in bindings/kotlin/README.md.
import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    alias(libs.plugins.android.library)
}

val dringgNative: Boolean = providers.gradleProperty("dringg.native").map { it.trim() == "true" }.getOrElse(false)
val repoRoot: File = rootProject.projectDir.resolve("../..").canonicalFile
// ABIs to build the shim for (comma-separated); each needs a prebuilt libdringg.so (see README.md).
val dringgAbis: List<String> = (providers.gradleProperty("dringg.abis").orNull ?: "arm64-v8a")
    .split(',').map { it.trim() }.filter { it.isNotEmpty() }
// Optional explicit core library (one ABI only); default: found per ABI by jni/CMakeLists.txt.
val dringgCoreLib: String = providers.gradleProperty("dringg.coreLib").orNull ?: ""
// The core links libc++ statically (scripts/build-core-android.sh); the shim does the same, so no libc++_shared.so.
val dringgStl: String = providers.gradleProperty("dringg.stl").orNull ?: "c++_static"
// The pinned NDK of the core build (third_party/android-ndk.version), unless overridden.
val dringgNdk: String? = providers.gradleProperty("dringg.ndkVersion").orNull
    ?: repoRoot.resolve("third_party/android-ndk.version").takeIf { it.exists() }
        ?.readLines()?.firstOrNull { it.startsWith("NDK_VERSION=") }?.substringAfter('=')?.trim()

android {
    namespace = "org.dringg.binding"
    compileSdk = 37

    defaultConfig {
        minSdk = 26
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        consumerProguardFiles("consumer-rules.pro")
        buildConfigField("boolean", "NATIVE_BUILD", dringgNative.toString())
        if (dringgNative) {
            ndk { abiFilters += dringgAbis }
            externalNativeBuild {
                cmake {
                    arguments += listOf(
                        "-DANDROID_STL=$dringgStl",
                        "-DDRINGG_REPO_ROOT=${repoRoot.path}",
                        "-DDRINGG_CORE_LIBRARY=$dringgCoreLib",
                        "-DDRINGG_CORE_INCLUDE=${repoRoot.resolve("core/include").path}",
                    )
                }
            }
        }
    }

    buildFeatures { buildConfig = true }

    if (dringgNative) {
        dringgNdk?.let { ndkVersion = it }
        externalNativeBuild {
            cmake {
                path = file("jni/CMakeLists.txt")
            }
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
    }
}

kotlin {
    compilerOptions {
        jvmTarget.set(JvmTarget.JVM_17)
    }
}

dependencies {
    implementation(libs.kotlinx.coroutines.core)
    testImplementation(libs.junit4)
    testImplementation(libs.kotlinx.coroutines.test)
    androidTestImplementation(libs.junit4)
    androidTestImplementation(libs.androidx.test.runner)
    androidTestImplementation(libs.androidx.test.ext.junit)
}
