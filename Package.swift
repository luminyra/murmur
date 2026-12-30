// swift-tools-version: 6.2
import PackageDescription

// SwiftPM 支持从仓库根目录或 clients/apple 引用同一份清单。
let apple = Context.packageDirectory.hasSuffix("/clients/apple") ? "" : "clients/apple/"

let package = Package(
    name: "LuminyraMurmur",
    platforms: [.iOS(.v16), .macCatalyst(.v16), .macOS(.v13)],
    products: [.library(name: "LuminyraMurmur", targets: ["LuminyraMurmur"])],
    targets: [
        .target(name: "LuminyraMurmur", path: apple + "Sources/LuminyraMurmur"),
        .testTarget(name: "LuminyraMurmurTests", dependencies: ["LuminyraMurmur"],
                    path: apple + "Tests/LuminyraMurmurTests"),
    ],
    swiftLanguageModes: [.v6]
)
