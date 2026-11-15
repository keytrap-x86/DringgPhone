// swift-tools-version: 6.0
import PackageDescription

// macOS 14 is the floor: the store uses the Observation framework (`@Observable`, macOS 14+).
// The prebuilt core (PJSIP/OpenSSL/Opus) is built for macOS 27, so the linker prints
// "built for newer macOS" warnings regardless of this value (see README); they are not errors.
// Build the core first if missing: scripts/build-core-apple.sh
let package = Package(
    name: "DringgPhone",
    // User-facing text lives in a String Catalog (Sources/DringgPhoneUI/Resources/Localizable.xcstrings); English is the
    // development language. A new language = its translations in that catalog and in the shared one of apps/apple-shared
    // (see README, "Languages"), plus its code in CFBundleLocalizations written by Scripts/bundle.sh.
    defaultLocalization: "en",
    platforms: [.macOS(.v14)],
    products: [
        .executable(name: "DringgPhone", targets: ["DringgPhone"]),
        .library(name: "DringgPhoneUI", targets: ["DringgPhoneUI"]),
    ],
    dependencies: [
        .package(path: "../../bindings/swift"),
        .package(path: "../apple-shared"),
    ],
    targets: [
        .target(
            name: "DringgPhoneUI",
            dependencies: [
                .product(name: "DringgKit", package: "swift"),
                .product(name: "DringgAppCore", package: "apple-shared"),
                .product(name: "DringgAppleServices", package: "apple-shared"),
            ],
            resources: [.process("Resources")]
        ),
        .executableTarget(name: "DringgPhone", dependencies: ["DringgPhoneUI"]),
        .testTarget(name: "DringgPhoneUITests", dependencies: ["DringgPhoneUI"]),
    ],
    swiftLanguageModes: [.v6]
)
