// swift-tools-version: 6.0
import PackageDescription

// All code of the iOS app (UIKit, CallKit, AVFAudio) lives in this package so it can be unit-tested; the Xcode project
// next to it (apps/ios/DringgPhone.xcodeproj) only adds the app bundle: main.swift, Info.plist, assets.
// Behaviour comes from apps/apple-shared (DringgAppCore/DringgAppleServices, ADR 0012); the core from bindings/swift.
// iOS only, iOS 17 (the shared store uses Observation). Needs build/apple/DringgCore.xcframework (scripts/build-core-apple.sh).
let package = Package(
    name: "DringgPhoneIOS",
    // User-facing text lives in a String Catalog (Sources/DringgPhoneIOSKit/Resources/Localizable.xcstrings); English is the
    // development language. A new language = its translations in that catalog and in the shared catalogs of apps/apple-shared,
    // plus its entries in apps/ios/DringgPhone/InfoPlist.xcstrings (see README, "Languages").
    defaultLocalization: "en",
    platforms: [.iOS(.v17)],
    products: [
        .library(name: "DringgPhoneIOSKit", targets: ["DringgPhoneIOSKit"]),
    ],
    dependencies: [
        .package(path: "../../apple-shared"),
        .package(path: "../../../bindings/swift"),
    ],
    targets: [
        .target(
            name: "DringgPhoneIOSKit",
            dependencies: [
                .product(name: "DringgAppCore", package: "apple-shared"),
                .product(name: "DringgAppleServices", package: "apple-shared"),
                .product(name: "DringgKit", package: "swift"),
            ],
            resources: [.process("Resources")],
            linkerSettings: [
                .linkedFramework("CallKit"),
                .linkedFramework("AVFAudio"),
                .linkedFramework("AVKit"),
                .linkedFramework("Network"),
                .linkedFramework("PushKit"),
                .linkedFramework("Security"),
            ]
        ),
        .testTarget(
            name: "DringgPhoneIOSKitTests",
            dependencies: [
                "DringgPhoneIOSKit",
                .product(name: "DringgAppCore", package: "apple-shared"),
                .product(name: "DringgKit", package: "swift"),
                .product(name: "DringgTestSupport", package: "apple-shared"),
            ]
        ),
    ],
    swiftLanguageModes: [.v6]
)
