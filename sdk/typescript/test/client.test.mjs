import assert from 'node:assert/strict'
import test from 'node:test'
import { MurmurClient, HttpError } from '@luminyra/murmur'

const baseUrl = 'https://gateway.test/api/'
function recording(...responses) {
  const calls = []
  const fetch = async (url, init) => {
    calls.push({ url, ...init })
    return responses.shift() ?? Response.json({})
  }
  return { options: { baseUrl, fetch, accessToken: 'current' }, calls }
}

test('only the reviewed user methods are exposed', () => {
  assert.equal(Object.getOwnPropertyNames(MurmurClient.prototype).length - 1, 19)
})

test('lists takedowns and appeals against one', async () => {
  const { options, calls } = recording()
  const client = new MurmurClient(options)
  await client.listTakedowns({ pageSize: 5 })
  await client.appealTakedown({ id: 'pst/1', text: 'why' })
  assert.deepEqual(calls.map(({ method, url, body }) => [method, String(url), body]), [
    ['GET', 'https://gateway.test/api/v1/feed/takedowns?pageSize=5', undefined],
    ['POST', 'https://gateway.test/api/v1/feed/takedowns/pst%2F1:appeal', '{"text":"why"}'],
  ])
})

test('binds the HTTP path, body, credentials and abort signal', async () => {
  const { options, calls } = recording()
  const controller = new AbortController()
  const { signal } = controller
  const client = new MurmurClient(options)
  await client.listPosts({ tags: ['x y', 'z'] }, signal)
  assert.equal(calls[0].method, 'GET')
  assert.equal(calls[0].url, baseUrl + 'v1/feed/posts?tags=x+y&tags=z')
  assert.deepEqual(calls[0].body && JSON.parse(calls[0].body), undefined)
  assert.equal(calls[0].headers.get('Authorization'), 'Bearer current')
  assert.equal(calls[0].credentials, 'omit')
  assert.equal(calls[0].redirect, 'error')

  let sent
  const stuck = new MurmurClient({ ...options, fetch: (_, init) => new Promise((_, reject) => {
    sent = init.signal
    sent.addEventListener('abort', () => reject(sent.reason))
    controller.abort()
  }) })
  await assert.rejects(stuck.listPosts({ tags: ['x y', 'z'] }, signal), { name: 'AbortError' })
  assert.ok(sent.aborted)
})

test('rejects service keys and reports HTTP errors', async () => {
  const options = { baseUrl: 'https://gateway.test',
    fetch: async () => Response.json({ code: 'DENIED' }, { status: 403 }) }
  for (const accessToken of ['sk_example', 'ward_sk_example', 'till_sk_example', 'parley_sk_example', 'berth_enroll_example', 'my-app_enroll_example']) {
    await assert.rejects(new MurmurClient({ ...options, accessToken }).listPosts({ tags: ['x y', 'z'] }), TypeError)
  }
  await assert.rejects(new MurmurClient({ ...options, accessToken: 'user' }).listPosts({ tags: ['x y', 'z'] }),
    error => error instanceof HttpError && error.status === 403 && error.code === 'DENIED')
})
