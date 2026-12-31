package dev.luminyra.murmur

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

data class FeedState(val posts: List<Post> = emptyList(), val hasMore: Boolean = false) {
    /** Resolve only the unique keys in this snapshot, in batches accepted by Crate. */
    suspend fun <T> resolveMedia(resolve: suspend (List<String>) -> Map<String, T>): Map<String, T> {
        val keys = posts.flatMap { it.content?.attachments.orEmpty() }.mapNotNull { it.key }.distinct()
        val result = mutableMapOf<String, T>()
        for (batch in keys.chunked(100)) {
            result.putAll(resolve(batch).filterKeys { it in batch })
        }
        return result
    }
}

private fun String.identifier(limit: Int = 128) = length in 1..limit && all { it.code in 33..126 }

/** A pair of surrogates counts once. */
private fun String.characters() = indices.count { it == 0 || !(this[it].isLowSurrogate() && this[it - 1].isHighSurrogate()) }

/** One filter, one signed-in user. Mutations and cursor changes are serialized. */
class MurmurFeed(private val client: MurmurClient, filter: ListPostsRequest = ListPostsRequest()) {
    private val query = filter.copy(tags = filter.tags?.toList())
    private val lock = Mutex()
    private var cursor: String? = null
    private val current = MutableStateFlow(FeedState())
    val state = current.asStateFlow()

    init {
        require(query.pageToken.isNullOrEmpty() && (query.pageSize ?: 0) in 0..100)
        require(query.tags.orEmpty().size <= 10)
        require(listOf(query.following == true, !query.author.isNullOrEmpty(),
            !query.audience.isNullOrEmpty(), !query.reaction.isNullOrEmpty()).count { it } <= 1)
    }

    suspend fun refresh() = lock.withLock { load(null) }
    suspend fun loadMore() = lock.withLock { cursor?.let { load(it) } ?: current.value }

    private suspend fun load(token: String?): FeedState {
        val page = client.listPosts(query.copy(pageToken = token))
        val next = page.nextPageToken?.takeIf { it.isNotEmpty() }
        check(next == null || next != token) { "Feed cursor did not advance" }
        val prior = if (token == null) emptyList() else current.value.posts
        val posts = (prior + page.posts.orEmpty()).associateBy { checkNotNull(it.id) }.values.toList()
        cursor = next
        return FeedState(posts, next != null).also { current.value = it }
    }

    private fun patch(id: String, transform: (Post) -> Post?) {
        current.value = current.value.copy(posts = current.value.posts.mapNotNull {
            if (it.id == id) transform(it) else it
        })
    }

    suspend fun react(postId: String, reaction: String, active: Boolean): ReactionSummary = lock.withLock {
        val result = if (active) client.addReaction(AddReactionRequest(postId, reaction))
            else client.removeReaction(RemoveReactionRequest(postId, reaction))
        patch(postId) { post ->
            if (query.reaction == reaction && result.mine != true) null
            else {
                val others = post.reactions.orEmpty().filterNot { it.reaction == reaction }
                post.copy(reactions = if (result.mine == true || (result.count ?: "0") != "0")
                    others + result.copy(reaction = reaction) else others)
            }
        }
        result
    }

    suspend fun comment(postId: String, requestId: String, text: String, replyTo: String? = null) = lock.withLock {
        require(requestId.identifier() && text.isNotBlank() && text.characters() <= 2_000)
        val result = client.addComment(AddCommentRequest(postId, requestId, text, replyTo))
        if (result.duplicate != true) {
            patch(postId) { it.copy(commentCount = ((it.commentCount ?: "0").toLong() + 1).toString()) }
        }
        result
    }

    /** Refresh explicitly after publishing. A new post might not match the current filter. */
    suspend fun publish(requestId: String, content: PostContent): CreatePostResponse {
        val media = content.attachments.orEmpty()
        require(requestId.identifier() && media.size <= 20 && media.all { it.key?.identifier(512) == true })
        require(media.distinctBy { it.key }.size == media.size)
        require(!content.text.isNullOrBlank() || media.isNotEmpty() || !content.refs.isNullOrEmpty())
        return client.createPost(CreatePostRequest(requestId, content))
    }
}
