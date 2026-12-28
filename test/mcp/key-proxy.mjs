// The conformance suite cannot send a credential, and Hadron's MCP endpoint answers nothing
// without one. This passes each request on with the project key added, and changes nothing else.
//
//   TARGET=http://127.0.0.1:18881 HADRON_API_KEY=... PROXY_PORT=18992 node key-proxy.mjs
import http from 'node:http'
import https from 'node:https'

const target = new URL(process.env.TARGET)
const client = target.protocol === 'https:' ? https : http

http
  .createServer((request, response) => {
    const headers = { ...request.headers, authorization: `Bearer ${process.env.HADRON_API_KEY}` }
    // A deployed instance is routed to by its name; a local one is given the Host as it came,
    // which one scenario depends on.
    if (client === https) headers.host = target.host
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
  .listen(Number(process.env.PROXY_PORT), '127.0.0.1')
