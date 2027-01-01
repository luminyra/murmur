# LuminyraMurmur

Swift 6.2 用户端 SDK，支持 iOS 16、Mac Catalyst 16 和 macOS 13 起的系统。提供动态、评论、回应、举报、关注和用户资料能力，运行时仅依赖系统框架。

## Swift Package Manager

在应用的 `Package.swift` 中引用相邻仓库，再把产品加入应用目标的依赖列表。

```swift
// Package.dependencies
.package(path: "../murmur")

// Target.dependencies
.product(name: "LuminyraMurmur", package: "murmur")
```

远程集成使用仓库根地址 `https://github.com/luminyra/murmur.git`，选择已包含此客户端的提交或标签。

## 使用

```swift
import Foundation
import LuminyraMurmur

func example(baseURL: URL, token: @escaping Murmur.AccessToken) async throws {
    let client = try MurmurClient(baseURL: baseURL, accessToken: token)
    let result = try await client.listPosts(.init(tags: ["swift"]))
    // 在应用中使用 result
    _ = result
}
```

`listPosts` 的 `tags` 逐项编码为重复查询参数。分页时使用响应中的游标或翻页令牌，保持筛选条件不变。

`listTakedowns` 列出当前用户被下架的帖子和评论及理由，`appealTakedown` 对其中一条申诉，每条只能申诉一次。两者需要 murmur v0.6.0。

`baseURL` 使用可信 HTTPS 地址，允许路径前缀，只有回环地址允许 HTTP。`accessToken` 在需要认证时读取当前用户的原始访问令牌，不含 `Bearer ` 前缀。不要在应用中嵌入服务密钥。默认传输使用 `URLSession` 并拒绝重定向。测试可注入 `transport`，自定义传输也需拒绝重定向。请求超过 30 秒没有收到数据会超时，长轮询另加等待时间。

`Murmur.ClientError` 表示客户端校验或响应格式错误。`Murmur.HTTPError` 提供 `status`、`code`、`message`、原始 `details` 和 `retryAfter`。网络错误、取消和解码错误原样抛出。请避免记录完整响应内容。

所有方法见 [API.swift](Sources/LuminyraMurmur/API.swift)。

## 维护接口

[`sdk/contract/rpc.json`](../../sdk/contract/rpc.json) 是各端共用的用户接口清单。生成器依据 `api/proto` 的 HTTP 绑定和消息定义生成 Swift 方法、请求和响应类型。按 protobuf JSON 约定，64 位整数使用十进制字符串，时间戳使用 RFC 3339 字符串，字节使用 Base64 字符串。服务端新增的枚举值解码为 `.unknown(原始值)`，`switch` 需处理该分支。

三端共用[同一个生成器](../typescript/tool/generate.mjs)。使用 Node.js 在仓库根目录执行以下操作，应用构建无须 Node.js。

```sh
cd sdk/typescript
npm ci
npm run generate
```

在 Luminyra 工作区中，从本仓库根目录通过 `tug dev run -only murmur -- swift test -j 2` 验证，远端需已配置 Swift 6.2。测试使用模拟传输，不访问真实用户数据。

### 分页、互动与媒体

为每个账号和筛选条件创建 `try MurmurFeed(client: client, filter: .init(following: true))`。先 `refresh()` 再 `nextPage()`，通过 `await feed.posts` 获取去重列表，`nextPageToken` 为空即到底。重复游标会报错。`setReaction(postID:reaction:enabled:)` 根据服务端结果更新列表，`comment(postID:text:requestID:replyTo:)` 避免重复请求重复增加评论数。请串行发起操作，并发写入会抛出 `Murmur.FeedError.busy`。

```swift
let request = try await Murmur.preparePost(requestID: draftID, content: .init(text: caption), media: images) { bytes in
    let file = try await crate.upload(bytes, purpose: "post", contentType: "image/png")
    return .init(key: file.key, contentType: "image/png")
}
let result = try await client.createPost(request)
```

应用注入上传实现，示例使用 Crate。最多 20 个不重复附件，按输入顺序上传。发布前持久化请求，超时重试直接复用同一请求，避免重复上传。发布后刷新列表以应用可见性规则。
