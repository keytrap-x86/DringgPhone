// Dringg Phone for Android. Modules:
//   :core-logic  pure Kotlin/JVM port of the shared app logic (no Android dependency)
//   :dringg      the Kotlin binding over the core's C ABI (Android library, lives in bindings/kotlin)
//   :app         the Compose app
pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "DringgPhoneAndroid"

include(":core-logic")
include(":app")
include(":dringg")
project(":dringg").projectDir = file("../../bindings/kotlin")
