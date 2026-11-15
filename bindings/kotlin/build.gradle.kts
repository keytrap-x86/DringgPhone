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
import java.util.Properties

plugins {
    alias(libs.plugins.android.library)
}

// dringg.native: "true" (required; fails when CMake or the core library is missing), "false" (JVM-only build), or
// "auto" (the default): native when the prebuilt core library exists for every ABI and CMake is found. Auto is what
// makes a plain Run from Android Studio produce an app with the engine once `pnpm build:core:android` has run.
val dringgNativeRequest: String = providers.gradleProperty("dringg.native").orNull?.trim()?.lowercase()?.takeIf { it.isNotEmpty() } ?: "auto"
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
// Directory holding dringg/dringg.h for the shim. Default: the working-tree header (authoritative). Override when the
// prebuilt libdringg.so was built from another revision, e.g. the committed one:
//   git show HEAD:core/include/dringg/dringg.h > build/android/include-head/dringg/dringg.h
//   -Pdringg.coreInclude=<repo>/build/android/include-head
val dringgCoreInclude: String = providers.gradleProperty("dringg.coreInclude").orNull?.trim()?.takeIf { it.isNotEmpty() }
    ?.let { File(it).let { f -> if (f.isAbsolute) f else repoRoot.resolve(it) }.canonicalPath }
    ?: repoRoot.resolve("core/include").path

// CMake for AGP's externalNativeBuild. The SDK may have no CMake package; then AGP needs `cmake.dir` (the directory
// whose bin/ holds cmake AND ninja, e.g. /opt/homebrew) in apps/android/local.properties. The CMake version AGP must
// accept is read from that installation (or forced with -Pdringg.cmakeVersion=x.y.z).
data class CMakeChoice(val dir: File?, val version: String?)
fun localProperty(name: String): String? {
    val f = rootProject.projectDir.resolve("local.properties")
    if (!f.exists()) return null
    val p = Properties()
    f.inputStream().use { p.load(it) }
    return p.getProperty(name)?.trim()?.takeIf { it.isNotEmpty() }
}
fun cmakeVersionOf(cmake: File): String? = runCatching {
    val proc = ProcessBuilder(cmake.path, "--version").redirectErrorStream(true).start()
    val text = proc.inputStream.bufferedReader().readText()
    proc.waitFor()
    Regex("""cmake version (\d+\.\d+\.\d+)""").find(text)?.groupValues?.get(1)
}.getOrNull()
fun chooseCMake(): CMakeChoice {
    val forced = providers.gradleProperty("dringg.cmakeVersion").orNull?.trim()?.takeIf { it.isNotEmpty() }
    localProperty("cmake.dir")?.let { dir ->
        val bin = File(dir, "bin/cmake")
        if (!bin.canExecute()) {
            throw GradleException("cmake.dir=$dir in apps/android/local.properties has no executable bin/cmake.")
        }
        if (!File(dir, "bin/ninja").canExecute()) {
            throw GradleException("cmake.dir=$dir has no bin/ninja next to cmake (AGP needs both in the same bin/).")
        }
        return CMakeChoice(File(dir), forced ?: cmakeVersionOf(bin))
    }
    val sdk = localProperty("sdk.dir") ?: System.getenv("ANDROID_HOME") ?: System.getenv("ANDROID_SDK_ROOT")
    val sdkCmake = sdk?.let { File(it, "cmake").listFiles()?.filter { d -> File(d, "bin/cmake").canExecute() } }.orEmpty()
    if (sdkCmake.isNotEmpty()) return CMakeChoice(null, forced ?: sdkCmake.maxByOrNull { it.name }!!.name)
    val hints = listOf("/opt/homebrew", "/usr/local", "/usr").filter { File(it, "bin/cmake").canExecute() && File(it, "bin/ninja").canExecute() }
    throw GradleException(
        "-Pdringg.native=true needs CMake (>= 3.22.1) and Ninja, and none was found: the Android SDK has no cmake package " +
            "and apps/android/local.properties sets no cmake.dir.\n" +
            "Add a line `cmake.dir=<dir whose bin/ holds cmake and ninja>` to apps/android/local.properties" +
            (if (hints.isNotEmpty()) " (found on this host: cmake.dir=${hints.first()})" else " (e.g. cmake.dir=/opt/homebrew after `brew install cmake ninja`)") +
            ", or install the SDK package with sdkmanager \"cmake;<version>\".",
    )
}
val dringgCorePresent: Boolean = dringgCoreLib.isNotEmpty() ||
    dringgAbis.all { repoRoot.resolve("build/android/jniLibs/$it/libdringg.so").exists() }
val dringgAutoCMake: Result<CMakeChoice>? =
    if (dringgNativeRequest == "auto" && dringgCorePresent) runCatching { chooseCMake() } else null
val dringgNative: Boolean = when (dringgNativeRequest) {
    "true" -> true
    "false" -> false
    else -> dringgAutoCMake?.isSuccess == true
}
if (dringgNativeRequest == "auto" && !dringgNative) {
    logger.warn(
        "dringg: building WITHOUT the native engine (the app will say the engine library is missing): " +
            if (!dringgCorePresent) "build/android/jniLibs/<abi>/libdringg.so not found, run `pnpm build:core:android` first."
            else "CMake not usable: ${dringgAutoCMake?.exceptionOrNull()?.message}",
    )
}
val dringgCMake: CMakeChoice? = if (dringgNative) (dringgAutoCMake?.getOrNull() ?: chooseCMake()) else null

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
                        "-DDRINGG_CORE_INCLUDE=$dringgCoreInclude",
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
                dringgCMake?.version?.let { version = it }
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
