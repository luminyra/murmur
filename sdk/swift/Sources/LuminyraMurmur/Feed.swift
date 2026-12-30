import Foundation

extension Murmur {
    public enum FeedError: Error { case busy }

    /// Upload first, then persist this request for retries. Only keys and media types reach Murmur.
    public static func preparePost<Media: Sendable>(
        requestID: String, content: PostContent, media: [Media],
        upload: @Sendable (Media) async throws -> Attachment
    ) async throws -> CreatePostRequest {
        try validateRequestID(requestID)
        var result = content
        var attachments = content.attachments ?? []
        guard attachments.count + media.count <= 20 else { throw ClientError.invalidInput }
        var keys = Set<String>()
        for attachment in attachments { try validate(attachment, keys: &keys) }
        for item in media {
            try Task.checkCancellation()
            let attachment = try await upload(item)
            try validate(attachment, keys: &keys)
            attachments.append(attachment)
        }
        result.attachments = attachments
        return .init(requestId: requestID, content: result)
    }

    private static func validate(_ attachment: Attachment, keys: inout Set<String>) throws {
        guard let key = attachment.key, (1...512).contains(key.utf8.count),
              key.utf8.allSatisfy({ (33...126).contains($0) }), keys.insert(key).inserted,
              let type = attachment.contentType, type.contains("/")
        else { throw ClientError.invalidInput }
    }

    fileprivate static func validateRequestID(_ value: String) throws {
        guard (1...128).contains(value.utf8.count), value.utf8.allSatisfy({ (33...126).contains($0) })
        else { throw ClientError.invalidInput }
    }
}

/// Owns one filtered timeline. Mutations apply to loaded rows only.
public actor MurmurFeed {
    private let client: MurmurClient
    private let filter: Murmur.ListPostsRequest
    private var tokens = Set<String>()
    private var busy = false
    public private(set) var posts: [Murmur.Post] = []
    public private(set) var nextPageToken: String?

    public init(client: MurmurClient, filter: Murmur.ListPostsRequest = .init()) throws {
        let modes = [filter.author, filter.audience, filter.reaction].compactMap { $0 }.filter { !$0.isEmpty }
        guard modes.count + (filter.following == true ? 1 : 0) <= 1,
              (filter.tags?.count ?? 0) <= 10, (0...100).contains(filter.pageSize ?? 0),
              filter.pageToken?.isEmpty != false else { throw Murmur.ClientError.invalidInput }
        self.client = client
        self.filter = filter
    }

    public func refresh() async throws {
        try await load(nil)
    }

    public func nextPage() async throws {
        guard let token = nextPageToken else { return }
        try await load(token)
    }

    private func begin() throws {
        try Task.checkCancellation()
        guard !busy else { throw Murmur.FeedError.busy }
        busy = true
    }

    private func load(_ token: String?) async throws {
        try begin()
        defer { busy = false }
        var input = filter
        input.pageToken = token
        let page = try await client.listPosts(input)
        try Task.checkCancellation()
        var seen = token == nil ? Set<String>() : tokens
        let next = page.nextPageToken ?? ""
        guard next.isEmpty || seen.insert(next).inserted else { throw Murmur.ClientError.invalidResponse }
        var combined = token == nil ? [] : posts
        var ids = Set(combined.compactMap(\.id))
        for post in page.posts ?? [] {
            guard let id = post.id, !id.isEmpty else { throw Murmur.ClientError.invalidResponse }
            if ids.insert(id).inserted { combined.append(post) }
        }
        posts = combined
        tokens = seen
        nextPageToken = next.isEmpty ? nil : next
    }

    @discardableResult
    public func setReaction(postID: String, reaction: String, enabled: Bool) async throws -> Murmur.ReactionSummary {
        try begin()
        defer { busy = false }
        let result: Murmur.ReactionSummary
        if enabled {
            result = try await client.addReaction(.init(postId: postID, reaction: reaction))
        } else {
            result = try await client.removeReaction(.init(postId: postID, reaction: reaction))
        }
        guard result.reaction == reaction else { throw Murmur.ClientError.invalidResponse }
        if let i = posts.firstIndex(where: { $0.id == postID }) {
            if filter.reaction == reaction && result.mine != true {
                posts.remove(at: i)
            } else {
                var values = posts[i].reactions ?? []
                if let j = values.firstIndex(where: { $0.reaction == reaction }) {
                    values[j] = result
                } else {
                    values.append(result)
                }
                posts[i].reactions = values
            }
        }
        return result
    }

    @discardableResult
    public func comment(postID: String, text: String, requestID: String,
                        replyTo: String? = nil) async throws -> Murmur.AddCommentResponse {
        try Murmur.validateRequestID(requestID)
        try begin()
        defer { busy = false }
        let result = try await client.addComment(.init(postId: postID, requestId: requestID, text: text, replyTo: replyTo))
        guard result.comment?.postId == postID else { throw Murmur.ClientError.invalidResponse }
        if result.duplicate != true, let i = posts.firstIndex(where: { $0.id == postID }),
           let count = Int64(posts[i].commentCount ?? "0"), count < Int64.max {
            posts[i].commentCount = String(count + 1)
        }
        return result
    }
}
