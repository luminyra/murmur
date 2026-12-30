import assert from 'node:assert/strict'
import test from 'node:test'
import { MurmurFeed, resolveMedia } from '../dist/index.js'

test('post iteration freezes filters, skips duplicate IDs and rejects cyclic cursors', async () => {
  const filters = { following: true, tags: ['docs'] }
  const feed = new MurmurFeed({ async listPosts({ tags, pageToken, following }) {
    assert.deepEqual(tags, ['docs'])
    assert.ok(following)
    return { posts: pageToken ? [{ id: '1' }, { id: '2' }] : [{ id: '1' }], nextPageToken: 'loop' }
  } })
  const posts = feed.posts(filters)
  filters.tags.push('changed')
  assert.equal((await posts.next()).value.id, '1')
  assert.equal((await posts.next()).value.id, '2')
  await assert.rejects(posts.next(), /cursor/)
})

test('comment iteration respects cancellation even inside a page', async () => {
  const stop = new AbortController()
  const feed = new MurmurFeed({ async listComments({ replyTo }) {
    assert.equal(replyTo, 'c')
    return { comments: [{ id: 'a' }, { id: 'b' }] }
  } })
  const comments = feed.comments({ postId: 'p', replyTo: 'c' }, stop.signal)
  await comments.next()
  stop.abort()
  await assert.rejects(comments.next(), { name: 'AbortError' })
})

test('ordered reaction writes recover after an earlier error', async () => {
  const seen = []
  const feed = new MurmurFeed({
    async addReaction() { await Promise.resolve(); seen.push('+'); throw Error('offline') },
    async removeReaction() { seen.push('-'); return { mine: false } },
  })
  const add = feed.setReaction('p', 'heart', true)
  const remove = feed.setReaction('p', 'heart', false)
  await assert.rejects(add, /offline/)
  assert.equal((await remove).mine, false)
  assert.deepEqual(seen, ['+', '-'])
  await assert.rejects(feed.setReaction('p', '!', true), TypeError)
})

test('media publishing strips unrelated file data and preserves request IDs', async () => {
  const feed = new MurmurFeed({ createPost: async x => x, addComment: async x => x })
  const file = { key: 'a/k', contentType: 'image/png' }
  const post = await feed.publish('req', { attachments: [{ ...file, url: 'secret' }] })
  assert.deepEqual(post.content.attachments, [file])
  assert.equal(post.requestId, 'req')
  await assert.rejects(feed.publish('req', { attachments: [file, file] }), TypeError)
  await assert.rejects(feed.comment('', 'p', 'text'), TypeError)
  assert.equal((await feed.comment('req', 'p', 'text', { replyTo: 'a' })).replyTo, 'a')
})

test('media resolution preserves order and drops unavailable, expired and unsafe links', async () => {
  const client = { async getDownloadURLs({ variants }) {
    assert.deepEqual(variants, ['thumb'])
    return { downloads: ['b', 'a', 'd', 'e'].map(key => ({
      file: { key }, variantUrls: { thumb: key === 'b' ? 'http://bad' : 'https://img/' + key },
      expireTime: key === 'd' ? '2000-01-01' : undefined,
    })), unavailableKeys: ['e'] }
  } }
  assert.deepEqual(await resolveMedia(client, ['a', 'b', 'c', 'd', 'e'].map(key => ({ key })), { variant: 'thumb' }),
    ['https://img/a', undefined, undefined, undefined, undefined])
})
