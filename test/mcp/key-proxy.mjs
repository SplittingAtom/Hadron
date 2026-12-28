// The conformance suite cannot send a credential, and Hadron's MCP endpoint answers nothing
// without one. This passes each request on with the project key added and, for a deployed target,
// the proxy's own name replaced by the target's (upstream-headers.mjs). It changes nothing else.
//
//   TARGET=http://127.0.0.1:18881 HADRON_API_KEY=... PROXY_PORT=18992 node key-proxy.mjs
import http from 'node:http'
import https from 'node:https'
import { upstreamHeaders } from './upstream-headers.mjs'

const target = new URL(process.env.TARGET)
const client = target.protocol === 'https:' ? https : http
const key = process.env.HADRON_API_KEY
const port = Number(process.env.PROXY_PORT)

http
  .createServer((request, response) => {
    const headers = upstreamHeaders(request.headers, { target, key, port })
    const upstream = client.request(
      { hostname: target.hostname, port: target.port, path: request.url, method: request.method, headers },
      (answer) => {
        response.writeHead(answer.statusCode, answer.headers)
        answer.pipe(response)
      },
    )
    upstream.on('error', (error) => {
      if (!response.headersSent) response.writeHead(502)
      response.end(String(error))
    })
    request.pipe(upstream)
  })
  .listen(port, '127.0.0.1')
