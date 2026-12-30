import type { Murmur, MurmurClient } from './murmur.js'

async function* iterate<T extends { id?: string }>(
  token: string | undefined, signal: AbortSignal | undefined,
  load: (pageToken?: string) => Promise<{ items?: T[]; nextPageToken?: string }>,
): AsyncGenerator<T> {
  const seen = new Set<string>()
  const cursors = new Set<string>()
  do {
    signal?.throwIfAborted()
    if (token && cursors.has(token)) throw new Error('Repeated feed cursor')
    if (token) cursors.add(token)
    const page = await load(token)
    signal?.throwIfAborted()
    for (const item of page.items ?? []) {
      signal?.throwIfAborted()
      if (!item.id) throw new Error('Missing feed item ID')
      if (!seen.has(item.id)) {
        seen.add(item.id)
        yield item
      }
    }
    token = page.nextPageToken
  } while (token)
}

function requestID(value: string) {
  if (typeof value !== 'string' || !/^[!-~]{1,128}$/.test(value)) throw new TypeError('Expected a stable request ID')
  return value
}

type FeedClient = Pick<MurmurClient, 'listPosts' | 'listComments' | 'addReaction' | 'removeReaction' | 'createPost' | 'addComment'>

export class MurmurFeed {
  readonly #writes = new Map<string, Promise<void>>()
  constructor(private readonly client: FeedClient) {}

  posts(input: Murmur.ListPostsRequest = {}, signal?: AbortSignal): AsyncGenerator<Murmur.Post> {
    const filters = { ...input, tags: input.tags?.slice() }
    return iterate(input.pageToken, signal, async pageToken => {
      const { posts, nextPageToken } = await this.client.listPosts({ ...filters, pageToken }, signal)
      return { items: posts, nextPageToken }
    })
  }

  comments(input: Murmur.ListCommentsRequest, signal?: AbortSignal): AsyncGenerator<Murmur.Comment> {
    const filters = { ...input }
    return iterate(input.pageToken, signal, async pageToken => {
      const { comments, nextPageToken } = await this.client.listComments({ ...filters, pageToken }, signal)
      return { items: comments, nextPageToken }
    })
  }

  async setReaction(postId: string, reaction: string, active: boolean, signal?: AbortSignal): Promise<Murmur.ReactionSummary> {
    if (!/^[a-z][a-z0-9_]{0,31}$/.test(reaction)) throw new TypeError('Invalid reaction')
    const key = JSON.stringify([postId, reaction])
    const write = (this.#writes.get(key) ?? Promise.resolve()).then(() => {
      signal?.throwIfAborted()
      return active
        ? this.client.addReaction({ postId, reaction }, signal)
        : this.client.removeReaction({ postId, reaction }, signal)
    })
    const tail = write.then(() => {}, () => {})
    this.#writes.set(key, tail)
    try { return await write }
    finally { if (this.#writes.get(key) === tail) this.#writes.delete(key) }
  }

  async publish(requestId: string, content: Murmur.PostContent, signal?: AbortSignal) {
    const files = content.attachments ?? []
    if (files.length > 20 || new Set(files.map(file => file.key)).size !== files.length) throw new TypeError('Invalid attachment list')
    const attachments = files.map(({ key, contentType }) => {
      if (!key || !/^[!-~]{1,512}$/.test(key) || key.includes('://') || !contentType || contentType.length > 127 ||
          !/^[a-zA-Z0-9!#$&^_.+-]+\/[a-zA-Z0-9!#$&^_.+-]+$/.test(contentType)) throw new TypeError('Invalid attachment')
      return { key, contentType }
    })
    return this.client.createPost({ requestId: requestID(requestId), content: { ...content, attachments } }, signal)
  }

  async comment(requestId: string, postId: string, text: string, options: { replyTo?: string; signal?: AbortSignal } = {}) {
    if (!text.trim()) throw new TypeError('Comment is empty')
    return this.client.addComment({ postId, requestId: requestID(requestId), text, replyTo: options.replyTo }, options.signal)
  }
}

interface MediaClient {
  getDownloadURLs(input: { keys: string[]; variants?: string[] }, signal?: AbortSignal): Promise<{
    downloads?: { file?: { key?: string }; url?: string; expireTime?: string; variantUrls?: Record<string, string> }[]
    unavailableKeys?: string[]
  }>
}

/** Resolve a post's media at display time. Keep a placeholder for each unavailable file. */
export async function resolveMedia(client: MediaClient, files: readonly Murmur.Attachment[],
  options: { variant?: string; signal?: AbortSignal } = {}): Promise<(string | undefined)[]> {
  const { signal, variant } = options
  signal?.throwIfAborted()
  if (files.length > 20) throw new RangeError('Too many attachments')
  const order = files.map(file => file.key)
  const keys = [...new Set(order.filter((key): key is string => !!key))]
  if (!keys.length) return order.map(() => undefined)
  const { downloads, unavailableKeys } = await client.getDownloadURLs({ keys, variants: variant ? [variant] : undefined }, signal)
  signal?.throwIfAborted()
  const urls = new Map<string, string>()
  for (const item of downloads ?? []) {
    const key = item.file?.key
    const url = variant ? item.variantUrls?.[variant] : item.url
    if (!key || unavailableKeys?.includes(key) || !url || (item.expireTime && !(Date.parse(item.expireTime) > Date.now()))) continue
    try {
      const parsed = new URL(url)
      if (parsed.protocol === 'https:' && !parsed.username && !parsed.password) urls.set(key, parsed.href)
    } catch { /* Keep the placeholder. */ }
  }
  return order.map(key => key ? urls.get(key) : undefined)
}
