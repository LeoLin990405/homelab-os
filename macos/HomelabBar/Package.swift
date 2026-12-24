// swift-tools-version: 5.10
import PackageDescription

let package = Package(
    name: "HomelabBar",
    platforms: [
        .macOS(.v14)
    ],
    products: [
        .executable(name: "HomelabBar", targets: ["HomelabBar"])
    ],
    targets: [
        .executableTarget(
            name: "HomelabBar",
            path: "Sources/HomelabBar"
        )
    ]
)
