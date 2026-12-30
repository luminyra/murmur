import { MurmurClient, type HttpOptions } from '@luminyra/murmur'

declare const options: HttpOptions
new MurmurClient(options).listPosts({ tags: ['example'] })
// @ts-expect-error Outside the typed user API.
new MurmurClient(options).listPosts({ tags: 1 })

import { MurmurFeed, resolveMedia } from '@luminyra/murmur'
const feed = new MurmurFeed(new MurmurClient(options))
for await (const post of feed.posts({ following: true })) {
  await resolveMedia({ getDownloadURLs: async () => ({}) }, post.content?.attachments ?? [])
}
feed.setReaction('post', 'like', true)
