import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
import Testing
import LuminyraMurmur

private let base = URL(string: "https://gateway.test/api/")!

@Test func requestBinding() async throws {
    let client = try MurmurClient(baseURL: base, accessToken: { "user" }, transport: { request in
        #expect(request.httpMethod == "GET")
        #expect(request.url?.absoluteString == base.absoluteString + "v1/feed/posts?tags=a%20b&tags=c%2B")
        #expect(request.value(forHTTPHeaderField: "Authorization") == "Bearer user")
        #expect(request.httpBody == nil)
        return (Data(#"{}"#.utf8), HTTPURLResponse(url: base, statusCode: 200, httpVersion: nil, headerFields: nil)!)
    })
    _ = try await client.listPosts(.init(tags: ["a b","c+"]))
}

@Test func rejectsUnsafeCredentials() async throws {
    #expect(throws: Murmur.ClientError.self) {
        _ = try MurmurClient(baseURL: URL(string: "http://example.test/")!, accessToken: { nil })
    }
    for token in ["", "sk_x", "till_sk_x", "ward_sk_x", "parley_sk_x", "berth_enroll_x", "my-app_enroll_x", "Bearer bad", "x\r\ny"] {
        let client = try MurmurClient(baseURL: base, accessToken: { token }, transport: { _ in
            Issue.record("Unexpected network call")
            throw CancellationError()
        })
        await #expect(throws: Murmur.ClientError.self) {
            _ = try await client.listPosts(.init(tags: ["a b","c+"]))
        }
    }
}

@Test func errorDetails() async throws {
    let client = try MurmurClient(baseURL: base, accessToken: { "user" }, transport: { _ in
        let response = HTTPURLResponse(url: base, statusCode: 429, httpVersion: nil, headerFields: ["Retry-After": "7"])!
        return (Data(#"{"details":[{"reason":"RATE_LIMITED"}]}"#.utf8), response)
    })
    do {
        _ = try await client.listPosts(.init(tags: ["a b","c+"]))
        Issue.record("Expected HTTP error")
    } catch let error as Murmur.HTTPError {
        #expect(error.code == "RATE_LIMITED")
        #expect(error.status == 429)
        #expect(error.retryAfter == "7")
    }
}

@Test func feedDeduplicatesAndAppliesActivity() async throws {
    let client = try MurmurClient(baseURL: base, accessToken: { "user" }, transport: { request in
        let payload: String
        if request.httpMethod == "PUT" {
            payload = #"{"reaction":"like","mine":true,"count":"1"}"#
        } else if request.httpMethod == "POST" {
            payload = #"{"comment":{"postId":"a","id":"c"},"duplicate":true}"#
        } else if request.url?.query?.contains("pageToken=two") == true {
            payload = #"{"posts":[{"id":"a"},{"id":"b"}]}"#
        } else {
            payload = #"{"posts":[{"id":"a","commentCount":"1"}],"nextPageToken":"two"}"#
        }
        return (Data(payload.utf8), HTTPURLResponse(url: base, statusCode: 200, httpVersion: nil, headerFields: nil)!)
    })
    #expect(throws: Murmur.ClientError.self) { _ = try MurmurFeed(client: client, filter: .init(following: true, author: "a")) }
    let feed = try MurmurFeed(client: client)
    try await feed.refresh()
    try await feed.nextPage()
    try await feed.setReaction(postID: "a", reaction: "like", enabled: true)
    try await feed.comment(postID: "a", text: "reply", requestID: "retry")
    let posts = await feed.posts
    #expect(posts.compactMap(\.id) == ["a", "b"])
    #expect(posts.first?.reactions?.first?.mine == true)
    #expect(posts.first?.commentCount == "1")
}

@Test func preparedMediaCanBeReusedWithoutUploadingAgain() async throws {
    let request = try await Murmur.preparePost(requestID: "stable", content: .init(text: "caption"), media: ["a", "b"]) {
        .init(key: "app/" + $0, contentType: "image/webp")
    }
    #expect(request.content?.attachments?.compactMap(\.key) == ["app/a", "app/b"])
    #expect(request.requestId == "stable")
    await #expect(throws: Murmur.ClientError.self) {
        _ = try await Murmur.preparePost(requestID: "id", content: .init(), media: ["a", "a"]) {
            .init(key: $0, contentType: "image/png")
        }
    }
}
