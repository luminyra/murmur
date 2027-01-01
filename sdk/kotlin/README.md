# Murmur for Kotlin, Android and iOS

Publish and browse posts, manage comments, reactions, subscriptions and reports. `listTakedowns` lists what was taken down of the user, and why, and `appealTakedown` objects to one of them, once. Both need murmur v0.6.0.

## Local integration

This Kotlin Multiplatform library runs on the JVM, Android 8 (API 26) or newer, and iOS on arm64 devices and simulators. It is built with JDK 17, Kotlin 2.5.0, Ktor 3.6.3 and Android Gradle Plugin 9.5.3, so the build needs the Android SDK, also for a JVM app. Add the build in `settings.gradle.kts`, adjusting the path to your checkout.

```kotlin
includeBuild("../murmur/sdk/kotlin") { name = "luminyra-murmur" }
```

Keep the name, which tells the SDKs of different services apart. In the module's `build.gradle.kts`, use the local dependency with Google's Maven repository and Maven Central enabled. In a multiplatform module it belongs to `commonMain`.

```kotlin
dependencies {
    implementation("dev.luminyra:luminyra-murmur:local")
}
```

An Android app needs compile SDK 37 or newer. If its root project already selects Kotlin 2.5.0, keep that setting. Otherwise, the `apply false` declaration updates the Kotlin compiler used by Android Gradle Plugin 9.5.3 so it can read the SDK's metadata.

```kotlin
plugins {
    id("com.android.application") version "9.5.3"
    kotlin("jvm") version "2.5.0" apply false
}

android {
    compileSdk { version = release(37) { minorApiLevel = 1 } }
    defaultConfig { minSdk = 26 }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}
```

Android apps need `android.permission.INTERNET`. Use the HTTPS endpoint for your deployment. Cleartext is allowed only on loopback. The suspending token provider supplies the current user access token without a Bearer prefix. Never embed service keys in an app.

```kotlin
import dev.luminyra.murmur.*

suspend fun example(endpoint: String, token: suspend () -> String?, cursor: String? = null): ListPostsResponse {
    val client = MurmurClient(endpoint, token)
    return client.listPosts(ListPostsRequest(pageSize = 20, pageToken = cursor))
}
```

Pass `nextPageToken` to the next call until empty. Keep filters unchanged. Supply `tags` as a list and the client sends a query parameter for each tag.

Coroutine cancellation cancels the underlying HTTP call. Catch `HttpError` for service failures and inspect `status`, `code` and `retryAfter`. Other network failures throw `kotlinx.io.IOException`, which is `java.io.IOException` on the JVM and Android. Avoid logging tokens, response details or request bodies. The SDK disables redirects and automatic connection retries. A request takes at most 30 seconds, plus the wait of a long poll. Requests go through OkHttp on the JVM and Android and through URLSession on iOS. You can pass a Ktor `HttpClient` of your own, without the `HttpCookies` and `HttpRedirect` plugins. If it has `HttpTimeout`, its limits apply instead.

## Contract

The generated [MurmurClient and models](src/commonMain/kotlin/dev/luminyra/murmur/MurmurClient.kt) follow ProtoJSON. Pass 64-bit integers as decimal strings. An enumeration keeps a value that this version does not know, so give every `when` an `else` branch. Review user permissions before changing the [RPC list](../../sdk/contract/rpc.json). After editing that list or the [service definitions](../../api/proto/), regenerate from the repository root. One [generator](../typescript/tool/generate.mjs) writes all three clients.

```sh
cd sdk/typescript
npm ci
npm run generate
```

Gradle uses the checked-in sources directly and does not require Node.js.

## Feed, interaction and media

Create a `MurmurFeed` for one user and filter. Observe `feed.state`, call `refresh()` for the first page, then `loadMore()` while `hasMore` is true, including after an empty page. Duplicate post IDs collapse in server order. `react` applies the server summary, including private reactions with zero public count. Only a new comment increments the local count.

```kotlin
val feed = MurmurFeed(client, ListPostsRequest(following = true))
val page = feed.refresh()
val downloads = page.resolveMedia { keys ->
    crate.getDownloadURLs(GetDownloadURLsRequest(keys)).downloads.orEmpty()
        .associateBy { requireNotNull(it.file?.key) }
}
feed.react(postId, "like", true)
feed.comment(postId, savedCommentId, "Thanks")
feed.publish(savedPostId, PostContent(attachments = listOf(Attachment(fileKey, "image/webp"))))
```

Keep distinct stable request IDs for comment and post retries. Upload media before posting and store keys only. The optional resolver accepts an app-provided function (here from Crate), batches up to 100 keys and ignores unrelated results. Never persist signed URLs. Refresh explicitly after publishing since visibility and feed membership come from the server.

## Tests

From the Luminyra workspace root run `tug dev run -C murmur/sdk/kotlin -- gradle test`. Tests use a simulated transport and require no credentials. On a Mac, `gradle iosSimulatorArm64Test` runs them on an iOS simulator, and `-Pios.simulator=<name>` on one that has already started.
