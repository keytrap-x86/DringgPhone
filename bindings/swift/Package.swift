// swift-tools-version: 6.0
import PackageDescription

// Build the xcframework first (macOS + iOS device + iOS simulator slices): scripts/build-core-apple.sh
let package = Package(
    name: "DringgKit",
    platforms: [.macOS(.v13), .iOS(.v16)],
    products: [.library(name: "DringgKit", targets: ["DringgKit"])],
    targets: [
        .binaryTarget(name: "DringgCore", path: "../../build/apple/DringgCore.xcframework"),
        .target(
            name: "DringgKit",
            dependencies: ["DringgCore"],
            linkerSettings: [
                .linkedLibrary("c++"),
                .linkedLibrary("sqlite3"),  // the core stores saved accounts / call history with the system SQLite
                .linkedLibrary("resolv"),  // system DNS server discovery on macOS and iOS (core dns_config.cpp)
                .linkedFramework("Foundation"),
                .linkedFramework("AudioToolbox"),
                .linkedFramework("CoreFoundation"),
                .linkedFramework("Security"),  // Keychain trust-store export on macOS; PJSIP's Darwin TLS objects on both
                // macOS audio (PJSIP's CoreAudio backend)
                .linkedFramework("CoreAudio", .when(platforms: [.macOS])),
                .linkedFramework("AudioUnit", .when(platforms: [.macOS])),
                .linkedFramework("CoreServices", .when(platforms: [.macOS])),
                .linkedFramework("AppKit", .when(platforms: [.macOS])),
                // iOS audio: PJSIP's CoreAudio backend (RemoteIO + AVAudioSession), as in its own iOS build,
                // and Network.framework for PJSIP's Apple SSL backend (PJ_SSL_SOCK_IMP_APPLE, CORE-040).
                .linkedFramework("CoreAudio", .when(platforms: [.iOS])),
                .linkedFramework("AVFoundation", .when(platforms: [.iOS])),
                .linkedFramework("CFNetwork", .when(platforms: [.iOS])),
                .linkedFramework("Network", .when(platforms: [.iOS])),
                .linkedFramework("UIKit", .when(platforms: [.iOS])),
            ]
        ),
        .testTarget(name: "DringgKitTests", dependencies: ["DringgKit", "DringgCore"]),
    ],
    swiftLanguageModes: [.v6]
)
