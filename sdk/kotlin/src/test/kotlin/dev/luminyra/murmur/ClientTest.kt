package dev.luminyra.murmur

import kotlin.test.*
import kotlinx.coroutines.runBlocking
import okhttp3.*
import okhttp3.ResponseBody.Companion.toResponseBody

class ClientTest {
    private val base = "https://api.test/gateway"
    private fun mock(handler: (Request) -> Response) = OkHttpClient.Builder()
        .addInterceptor { handler(it.request()) }.build()

    private fun Request.reply(json: String = "{}", status: Int = 200) = Response.Builder()
        .request(this).protocol(Protocol.HTTP_1_1).code(status).message("test")
        .body(json.toResponseBody()).build()

    @Test fun rejectServiceCredentialsBeforeTransport() = runBlocking {
        val client = mock { error("Unexpected transport call") }
        for (token in listOf("sk_test", "ward_sk_test", "till_sk_test", "parley_sk_test", "berth_enroll_x", "my-app_enroll_x", "mk_bad", "a b")) {
            val http = ServiceHttp(base, { token }, client)
            assertFailsWith<IllegalArgumentException> { http.request<Unit>("GET", "/test") }
        }
    }

    @Test fun readErrorDetailsAndBackoff() = runBlocking {
        val client = mock {
            it.reply("""{"message":"slow","details":[{"reason":"LIMIT"}]}""", 429)
                .newBuilder().header("Retry-After", "10").build()
        }
        val http = ServiceHttp(base, { "user" }, client)
        val error = assertFailsWith<HttpError> { http.request<Unit>("GET", "/test") }
        assertEquals(429, error.status)
        assertEquals("LIMIT", error.code)
        assertEquals("10", error.retryAfter)
    }

    @Test fun repeatTagsAndReadNextPage() = runBlocking {
        lateinit var request: Request
        val client = MurmurClient(base, { "user" }, mock {
            request = it
            it.reply("""{"nextPageToken":"next","future":true}""")
        })
        val page = client.listPosts(ListPostsRequest(tags = listOf("x y", "z")))
        assertEquals("next", page.nextPageToken)
        assertEquals(listOf("x y", "z"), request.url.queryParameterValues("tags"))
    }

    @Test fun feedMergesPagesAndResolvesDistinctKeys() = runBlocking {
        val requests = mutableListOf<Request>()
        val feed = MurmurFeed(MurmurClient(base, { "user" }, mock {
            requests += it
            if (requests.size == 1) it.reply("""{"posts":[{"id":"1"}],"nextPageToken":"x"}""")
            else it.reply("""{"posts":[{"id":"1","content":{"attachments":[{"key":"a"}]}},{"id":"2","content":{"attachments":[{"key":"a"},{"key":"b"}]}}]}""")
        }), ListPostsRequest(author = "u"))
        assertTrue(feed.refresh().hasMore)
        val page = feed.loadMore()
        assertFalse(page.hasMore)
        assertEquals(2, page.posts.size)
        assertEquals("u", requests.last().url.queryParameter("author"))
        assertEquals("x", requests.last().url.queryParameter("pageToken"))
        assertEquals(mapOf("a" to 1), page.resolveMedia {
            assertEquals(listOf("a","b"), it)
            mapOf("a" to 1,"unknown" to 2)
        })
    }

    @Test fun privateReactionsAndIdempotentComments() = runBlocking {
        var comments = 0
        val feed = MurmurFeed(MurmurClient(base, { "user" }, mock {
            when {
                it.url.encodedPath.endsWith("/comments") -> it.reply("""{"duplicate":${++comments > 1}}""")
                it.method == "PUT" -> it.reply("""{"reaction":"saved","mine":true}""")
                it.method == "DELETE" -> it.reply("""{"reaction":"saved"}""")
                else -> it.reply("""{"posts":[{"id":"p"}]}""")
            }
        }), ListPostsRequest(reaction = "saved"))
        feed.refresh()
        feed.react("p", "saved", true)
        repeat(2) { feed.comment("p", "id", "hello") }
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
