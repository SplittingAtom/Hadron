// node --test test/mcp/upstream-headers.test.mjs
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { upstreamHeaders } from './upstream-headers.mjs'

const deployed = { target: new URL('https://hadron.example.com'), key: 'k', port: 18992 }
const local = { ...deployed, target: new URL('http://127.0.0.1:18991') }

test("the proxy's own origin becomes the origin of a deployed target", () => {
  for (const host of ['127.0.0.1:18992', 'localhost:18992']) {
    const sent = upstreamHeaders({ host, origin: `http://${host}`, accept: 'a/b' }, deployed)
    assert.deepEqual(sent, {
      host: 'hadron.example.com',
      origin: 'https://hadron.example.com',
      accept: 'a/b',
      authorization: 'Bearer k',
    })
  }
})

test('any other Origin goes to a deployed target unchanged', () => {
  for (const [host, origin] of [
    ['127.0.0.1:18992', 'http://evil.example.com'],
    ['evil.example.com', 'http://evil.example.com'], // equal to the Host, but not the proxy
    ['evil.example.com', 'http://127.0.0.1:18992'], // the proxy, but not the Host
    ['localhost:18992', 'http://127.0.0.1:18992'],
    ['127.0.0.1:9999', 'http://127.0.0.1:9999'], // another port
    ['127.0.0.1:18992', 'https://127.0.0.1:18992'], // another scheme
    ['127.0.0.1:18992', 'null'],
  ]) {
    const sent = upstreamHeaders({ host, origin }, deployed)
    assert.equal(sent.origin, origin, `Host ${host}, Origin ${origin}`)
    assert.equal(sent.host, 'hadron.example.com')
  }
})

test('a request without an Origin gets none', () => {
  assert.equal('origin' in upstreamHeaders({ host: '127.0.0.1:18992' }, deployed), false)
})

test('a local target gets Host and Origin as they came', () => {
  const received = { host: '127.0.0.1:18992', origin: 'http://127.0.0.1:18992' }
  assert.deepEqual(upstreamHeaders(received, local), { ...received, authorization: 'Bearer k' })
})
