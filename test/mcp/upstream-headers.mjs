// The headers key-proxy.mjs sends on for a request it received on `port` of this machine: the
// project key is added and, for a deployed (https) target, the proxy's own name is replaced by
// the target's.
export function upstreamHeaders(received, { target, key, port }) {
  const headers = { ...received, authorization: `Bearer ${key}` }
  // A local instance is given the Host and Origin as they came, which one scenario depends on.
  if (target.protocol !== 'https:') return headers

  // A deployed instance is routed to by its name.
  headers.host = target.host
  // A request from the proxy's own origin is same-origin, and has to arrive as one. Any other
  // Origin goes through as it came: that the server refuses it is what the suite checks.
  const own = [`127.0.0.1:${port}`, `localhost:${port}`]
  if (own.includes(received.host) && received.origin === `http://${received.host}`) {
    headers.origin = target.origin
  }
  return headers
}
