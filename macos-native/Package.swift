// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "MeowPet",
    platforms: [
        .macOS(.v14)
    ],
    products: [
        .executable(name: "meow-pet", targets: ["MeowPet"])
    ],
    targets: [
        .executableTarget(
            name: "MeowPet",
            path: "Sources/MeowPet",
            swiftSettings: [
                .swiftLanguageMode(.v5)
            ],
            linkerSettings: [
                .linkedLibrary("sqlite3"),
                .linkedFramework("AppKit"),
                .linkedFramework("QuartzCore"),
                .linkedFramework("ImageIO"),
                .linkedFramework("Vision"),
                .linkedFramework("CoreImage"),
                .linkedFramework("Carbon")
            ]
        )
    ]
)
