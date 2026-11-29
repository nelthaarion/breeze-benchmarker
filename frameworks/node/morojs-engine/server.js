'use strict';
const engine = require('@morojs/engine');

// Fail at startup with the native loader's actionable diagnostic instead of waiting for
// endpoint readiness to time out when npm has not installed a matching Node ABI binary.
if (typeof engine.probe === 'function') {
  const native = engine.probe();
  if (!native.ok) {
    throw new Error(`MoroJS native engine unavailable (Node ${process.version}, ABI ${process.versions.modules}): ${native.error || 'no matching prebuilt binary'}`);
  }
  console.log(`MoroJS engine ${native.version} on Node ${process.version} (ABI ${native.abi}, ${native.platform}/${native.arch})`);
}

const num = (v) => Number.parseInt(v, 10) || 0;
function sumValues(b) {
  let sum = 0;
  for (let i = 0; i < b.values.length; i++) sum += b.values[i];
  return { name: b.name, count: b.values.length, sum };
}

// @morojs/engine exposes the Node HTTP parser's method index (GET=1, POST=3),
// not a zero-based enum of only the methods handled by this adapter. Accept string
// method names as well for forward compatibility with builds exposing that form.
const GET = 1;
const POST = 3;
const isGet = (method) => method === GET || method === 'GET' || method === 'get';
const isPost = (method) => method === POST || method === 'POST' || method === 'post';
const bodyText = (body) => {
  if (body == null) return '';
  if (typeof body === 'string') return body;
  if (Buffer.isBuffer(body)) return body.toString('utf8');
  if (body instanceof ArrayBuffer) return Buffer.from(body).toString('utf8');
  if (ArrayBuffer.isView(body)) return Buffer.from(body.buffer, body.byteOffset, body.byteLength).toString('utf8');
  return String(body);
};
const JSON_HEADERS = { 'content-type': 'application/json' };
const send = (reqId, status, headers, body) => engine.respond(reqId, status, headers, body);
const json = (reqId, value, extra) => send(reqId, 200, extra ? { ...JSON_HEADERS, ...extra } : JSON_HEADERS, JSON.stringify(value));

// The complete plaintext payload, prepared at startup and kept in memory; the
// /cached-plaintext handler only replays it.
const cachedPlaintext = 'Hello, World!';

// Bounded in-memory cache of complete serialized JSON responses, keyed by
// every input the response depends on (the exact name and the parsed age, the
// same two parameters /query reads). A Map keeps insertion order: a hit is
// refreshed (delete + set) and the oldest entry is evicted at capacity, which
// bounds memory; the benchmark's ~256-key working set never reaches it. The
// platform's cluster launcher gives each CPU its own process, so this cache is
// single-threaded and needs no lock.
const queryCache = new Map();
const QUERY_CACHE_CAP = 8192;

function cachedQuery(name, rawAge) {
  const age = num(rawAge);
  const key = name + '\0' + age;
  const hit = queryCache.get(key);
  if (hit !== undefined) {
    queryCache.delete(key);
    queryCache.set(key, hit); // refresh recency
    return hit;
  }
  const body = JSON.stringify({ name, age });
  queryCache.set(key, body);
  if (queryCache.size > QUERY_CACHE_CAP) {
    queryCache.delete(queryCache.keys().next().value); // evict the oldest entry
  }
  return body;
}

engine.serve(
  {
    onRequest(reqId, methodIdx, path, query, headers, body) {
      const q = new URLSearchParams(query || '');
      if (isGet(methodIdx)) {
        if (path === '/plaintext') return send(reqId, 200, { 'content-type': 'text/plain; charset=utf-8' }, 'Hello, World!');
        if (path === '/json') return json(reqId, { message: 'Hello, World!' });
        if (path === '/query') return json(reqId, { name: q.get('name'), age: num(q.get('age')) });
        if (path === '/headers') {
          const id = headers['x-bench-id'];
          return json(reqId, { id, name: headers['x-bench-name'] }, { 'x-echo-id': id });
        }
        if (path.startsWith('/route/') && path.length > 7 && !path.includes('/', 7)) return json(reqId, { id: num(path.slice(7)) });
        if (path === '/cached-plaintext') return send(reqId, 200, { 'content-type': 'text/plain; charset=utf-8' }, cachedPlaintext);
        if (path === '/cached-query') {
          // Hit or miss, the response body is the cached serialized JSON; on a
          // miss it is built exactly like /query builds it ({ name, age: num(age) }).
          return send(reqId, 200, JSON_HEADERS, cachedQuery(q.get('name'), q.get('age')));
        }
      } else if (isPost(methodIdx) && path === '/json') {
        try {
          return json(reqId, sumValues(JSON.parse(bodyText(body))));
        } catch (e) {
          return send(reqId, 400, null, null);
        }
      }
      return send(reqId, 404, null, null);
    },
    onAborted() {},
    onWritable() {},
  },
  { port: Number(process.env.PORT || 8080), reusePort: true }
);
