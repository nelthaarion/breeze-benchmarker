'use strict';
const uWS = require('uWebSockets.js');
uWS._cfg('silent');

const num = (v) => Number.parseInt(v, 10) || 0;
function sumValues(b) {
  let sum = 0;
  for (let i = 0; i < b.values.length; i++) sum += b.values[i];
  return { name: b.name, count: b.values.length, sum };
}

const port = Number(process.env.PORT || 8080);
const JSON_TYPE = 'application/json';
const app = uWS.App();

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

function reply(res, type, body, extra) {
  res.cork(() => {
    res.writeStatus('200 OK');
    res.writeHeader('Content-Type', type);
    if (extra) res.writeHeader('X-Echo-Id', extra);
    res.end(body);
  });
}
const params = (req) => new URLSearchParams(req.getQuery() || '');

app.get('/plaintext', (res) => reply(res, 'text/plain; charset=utf-8', 'Hello, World!'));
app.get('/json', (res) => reply(res, JSON_TYPE, JSON.stringify({ message: 'Hello, World!' })));
app.get('/query', (res, req) => {
  const q = params(req);
  reply(res, JSON_TYPE, JSON.stringify({ name: q.get('name'), age: num(q.get('age')) }));
});
app.get('/route/:id', (res, req) => reply(res, JSON_TYPE, JSON.stringify({ id: num(req.getParameter(0)) })));
app.get('/headers', (res, req) => {
  const id = req.getHeader('x-bench-id');
  reply(res, JSON_TYPE, JSON.stringify({ id, name: req.getHeader('x-bench-name') }), id);
});
app.get('/cached-plaintext', (res) => reply(res, 'text/plain; charset=utf-8', cachedPlaintext));
app.get('/cached-query', (res, req) => {
  const q = params(req);
  // Hit or miss, the response body is the cached serialized JSON; on a miss it
  // is built exactly like /query builds it ({ name, age: num(age) }).
  reply(res, JSON_TYPE, cachedQuery(q.get('name'), q.get('age')));
});
app.post('/json', (res) => {
  let buf = Buffer.alloc(0);
  res.onAborted(() => {});
  res.onData((chunk, last) => {
    buf = Buffer.concat([buf, Buffer.from(chunk)]);
    if (!last) return;
    try {
      reply(res, JSON_TYPE, JSON.stringify(sumValues(JSON.parse(buf.toString()))));
    } catch (e) {
      res.cork(() => res.writeStatus('400 Bad Request').end());
    }
  });
});
app.any('/*', (res) => res.cork(() => res.writeStatus('404 Not Found').end()));

app.listen(port, (token) => {
  if (!token) {
    console.error(`Failed to listen on port ${port}`);
    process.exit(1);
  }
});

