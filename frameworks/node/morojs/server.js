'use strict';

const num = (v) => Number.parseInt(v, 10) || 0;
function sumValues(b) {
  let sum = 0;
  for (let i = 0; i < b.values.length; i++) sum += b.values[i];
  return { name: b.name, count: b.values.length, sum };
}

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

(async () => {
  const { createApp } = await import('@morojs/moro');
  const app = await createApp({
    server: {
      // Use the Node listener so the platform's cluster can share the socket.
      engine: 'node',
      port: Number(process.env.PORT || 8080),
      host: '0.0.0.0',
      requestTracking: { enabled: false },
      requestLogging: { enabled: false },
      errorBoundary: { enabled: false },
    },
    logger: { level: 'warn' },
  });

  app.get('/plaintext').handler((req, res) => {
    res.setHeader('Content-Type', 'text/plain; charset=utf-8');
    res.end('Hello, World!');
  });
  app.get('/json').handler(() => ({ message: 'Hello, World!' }));
  app.get('/query').handler((req) => ({ name: req.query.name, age: num(req.query.age) }));
  app.get('/route/:id').handler((req) => ({ id: num(req.params.id) }));
  app.post('/json').handler((req) => sumValues(req.body));
  app.get('/headers').handler((req, res) => {
    const id = req.headers['x-bench-id'];
    res.setHeader('X-Echo-Id', id);
    return { id, name: req.headers['x-bench-name'] };
  });
  app.get('/cached-plaintext').handler((req, res) => {
    res.setHeader('Content-Type', 'text/plain; charset=utf-8');
    res.end(cachedPlaintext);
  });
  app.get('/cached-query').handler((req, res) => {
    // Hit or miss, the response body is the cached serialized JSON; on a miss
    // it is built exactly like /query builds it ({ name, age: num(age) }).
    res.setHeader('Content-Type', 'application/json');
    res.end(cachedQuery(req.query.name, req.query.age));
  });

  app.listen();
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
