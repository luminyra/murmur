// swift-tools-version: 6.2
import PackageDescription

// SwiftPM 支持从仓库根目录或 sdk/swift 引用同一份清单。
let swift = Context.packageDirectory.hasSuffix("/sdk/swift") ? "" : "sdk/swift/"

let package = Package(
    name: "LuminyraMurmur",
    platforms: [.iOS(.v16), .macCatalyst(.v16), .macOS(.v13)],
    products: [.library(name: "LuminyraMurmur", targets: ["LuminyraMurmur"])],
    targets: [
        .target(name: "LuminyraMurmur", path: swift + "Sources/LuminyraMurmur"),
        .testTarget(name: "LuminyraMurmurTests", dependencies: ["LuminyraMurmur"],
                    path: swift + "Tests/LuminyraMurmurTests"),
    ],
    swiftLanguageModes: [.v6]
)
