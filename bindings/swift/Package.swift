// swift-tools-version: 6.0
import PackageDescription

// Build the xcframework first: scripts/build-core-apple.sh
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
                .linkedFramework("Foundation"),
                .linkedFramework("CoreAudio", .when(platforms: [.macOS])),
                .linkedFramework("AudioUnit", .when(platforms: [.macOS])),
                .linkedFramework("CoreServices", .when(platforms: [.macOS])),
                .linkedFramework("AppKit", .when(platforms: [.macOS])),
                .linkedFramework("AudioToolbox"),
                .linkedFramework("Security", .when(platforms: [.macOS, .iOS])),
                .linkedFramework("CoreFoundation"),
            ]
        ),
        .testTarget(name: "DringgKitTests", dependencies: ["DringgKit", "DringgCore"]),
    ],
    swiftLanguageModes: [.v6]
)
