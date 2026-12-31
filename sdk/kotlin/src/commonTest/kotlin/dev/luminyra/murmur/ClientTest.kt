package dev.luminyra.murmur

import kotlin.test.*
import kotlinx.coroutines.runBlocking

class ClientTest {
    private val base = "https://api.test/gateway"

    @Test fun rejectServiceCredentialsBeforeTransport() = runBlocking {
        val client = mock { error("Unexpected transport call") }
        for (token in listOf("sk_test", "ward_sk_test", "till_sk_test", "parley_sk_test", "berth_enroll_x", "my-app_enroll_x", "mk_bad", "a b")) {
            val http = ServiceHttp(base, { token }, client)
            assertFailsWith<IllegalArgumentException> { http.request<Unit>("GET", "/test") }
        }
    }

    @Test fun readErrorDetailsAndBackoff() = runBlocking {
        val client = mock {
            Reply("""{"message":"slow","details":[{"reason":"LIMIT"}]}""", 429, "Retry-After" to "10")
        }
        val http = ServiceHttp(base, { "user" }, client)
        val error = assertFailsWith<HttpError> { http.request<Unit>("GET", "/test") }
        assertEquals(429, error.status)
        assertEquals("LIMIT", error.code)
        assertEquals("10", error.retryAfter)
    }

    @Test fun repeatTagsAndReadNextPage() = runBlocking {
        lateinit var request: Sent
        val client = MurmurClient(base, { "user" }, mock {
            request = it
            Reply("""{"nextPageToken":"next","future":true}""")
        })
        val page = client.listPosts(ListPostsRequest(tags = listOf("x y", "z")))
        assertEquals("next", page.nextPageToken)
        assertEquals(listOf("x y", "z"), request.url.parameters.getAll("tags"))
    }

    @Test fun feedMergesPagesAndResolvesDistinctKeys() = runBlocking {
        val requests = mutableListOf<Sent>()
        val feed = MurmurFeed(MurmurClient(base, { "user" }, mock {
            requests += it
            if (requests.size == 1) Reply("""{"posts":[{"id":"1"}],"nextPageToken":"x"}""")
            else Reply("""{"posts":[{"id":"1","content":{"attachments":[{"key":"a"}]}},{"id":"2","content":{"attachments":[{"key":"a"},{"key":"b"}]}}]}""")
        }), ListPostsRequest(author = "u"))
        assertTrue(feed.refresh().hasMore)
        val page = feed.loadMore()
        assertFalse(page.hasMore)
        assertEquals(2, page.posts.size)
        assertEquals("u", requests.last().url.parameters["author"])
        assertEquals("x", requests.last().url.parameters["pageToken"])
        assertEquals(mapOf("a" to 1), page.resolveMedia {
            assertEquals(listOf("a","b"), it)
            mapOf("a" to 1,"unknown" to 2)
        })
    }

    @Test fun privateReactionsAndIdempotentComments() = runBlocking {
        var comments = 0
        val feed = MurmurFeed(MurmurClient(base, { "user" }, mock {
            when {
                it.url.encodedPath.endsWith("/comments") -> Reply("""{"duplicate":${++comments > 1}}""")
                it.method == "PUT" -> Reply("""{"reaction":"saved","mine":true}""")
                it.method == "DELETE" -> Reply("""{"reaction":"saved"}""")
                else -> Reply("""{"posts":[{"id":"p"}]}""")
            }
        }), ListPostsRequest(reaction = "saved"))
        feed.refresh()
        feed.react("p", "saved", true)
        repeat(2) { feed.comment("p", "id", "hello") }
        assertFailsWith<IllegalArgumentException> { feed.comment("p", "long", "a".repeat(2_001)) }
        feed.comment("p", "emoji", "\uD83D\uDE00".repeat(2_000))
        val post = feed.state.value.posts.single()
        assertEquals("1", post.commentCount)
        assertEquals(true, post.reactions!!.single().mine)
        feed.react("p", "saved", false)
        assertTrue(feed.state.value.posts.isEmpty())
        assertFailsWith<IllegalArgumentException> {
            feed.publish("id", PostContent(attachments = listOf(Attachment("a"), Attachment("a"))))
        }
        Unit
    }
}
