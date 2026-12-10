// swift-tools-version: 6.0
import PackageDescription

// Shared logic of the Apple apps (macOS SwiftUI app now, iOS UIKit app next; ADR 0012).
// iOS 17 is the floor: the stores and models use the Observation framework (`@Observable`, iOS 17 / macOS 14).
// The prebuilt core (PJSIP/OpenSSL/Opus) comes with the binding package; build it first: scripts/build-core-apple.sh
let package = Package(
    name: "DringgAppShared",
    // User-facing text lives in String Catalogs (Localizable.xcstrings) inside the targets that own it; English is the
    // development language. Adding a language = adding its translations to those catalogs (and, in each app, listing it
    // under CFBundleLocalizations), nothing else.
    defaultLocalization: "en",
    platforms: [.macOS(.v14), .iOS(.v17)],
    products: [
        .library(name: "DringgAppCore", targets: ["DringgAppCore"]),
        .library(name: "DringgAppleServices", targets: ["DringgAppleServices"]),
        .library(name: "DringgTestSupport", targets: ["DringgTestSupport"]),
    ],
    dependencies: [
        .package(path: "../../bindings/swift"),
    ],
    targets: [
        // Pure logic. Imports only Foundation, Observation, os and DringgKit (enforced by ImportRuleTests).
        .target(
            name: "DringgAppCore",
            dependencies: [.product(name: "DringgKit", package: "swift")],
            resources: [.process("Resources")]
        ),
        // Apple-framework implementations that compile unchanged on macOS and iOS (Security, UserNotifications,
        // AVFoundation, Network). No AppKit, UIKit or SwiftUI.
        .target(
            name: "DringgAppleServices",
            dependencies: ["DringgAppCore", .product(name: "DringgKit", package: "swift")],
            resources: [.process("Resources")]
        ),
        // Shared test-only helpers (Foundation only, no XCTest so `swift build` succeeds).
        .target(name: "DringgTestSupport"),
        .testTarget(name: "DringgAppCoreTests", dependencies: ["DringgAppCore", "DringgTestSupport"]),
        .testTarget(name: "DringgAppleServicesTests", dependencies: ["DringgAppleServices", "DringgAppCore", "DringgTestSupport"]),
    ],
    swiftLanguageModes: [.v6]
)
