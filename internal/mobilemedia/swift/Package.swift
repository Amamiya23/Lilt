// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Mobilemedia",
    platforms: [.iOS(.v17)],
    products: [.library(name: "Mobilemedia", type: .dynamic, targets: ["Mobilemedia"])],
    dependencies: [],
    targets: [
        .target(
            name: "Mobilemedia",
            linkerSettings: [
                .linkedFramework("AVFoundation"),
                .linkedFramework("MediaPlayer"),
                .linkedFramework("UIKit"),
            ]
        ),
        .testTarget(name: "MobilemediaTests", dependencies: ["Mobilemedia"]),
    ],
    swiftLanguageModes: [.v5]
)
