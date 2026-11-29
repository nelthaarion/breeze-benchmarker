'use strict';
const Fastify = require('fastify');

const app = Fastify({ logger: false });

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
  const age = Number(rawAge);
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

app.get('/plaintext', async (req, reply) => {
  reply.type('text/plain; charset=utf-8');
  return 'Hello, World!';
});

app.get('/json', async () => ({ message: 'Hello, World!' }));

app.get('/query', async (req) => ({ name: req.query.name, age: Number(req.query.age) }));

app.get('/route/:id', async (req) => ({ id: Number(req.params.id) }));

app.post('/json', async (req) => {
  const { name, values } = req.body;
  let sum = 0;
  for (let i = 0; i < values.length; i++) sum += values[i];
  return { name, count: values.length, sum };
});

app.get('/headers', async (req, reply) => {
  const id = req.headers['x-bench-id'];
  reply.header('X-Echo-Id', id);
  return { id, name: req.headers['x-bench-name'] };
});

app.get('/cached-plaintext', async (req, reply) => {
  reply.type('text/plain; charset=utf-8');
  return cachedPlaintext;
});

app.get('/cached-query', async (req, reply) => {
  // Hit or miss, the response body is the cached serialized JSON; on a miss it
  // is built exactly like /query builds it ({ name, age: Number(age) }).
  reply.type('application/json; charset=utf-8');
  return cachedQuery(req.query.name, req.query.age);
});


app.listen({ port: Number(process.env.PORT || 8080), host: '0.0.0.0' }).catch((err) => {
  console.error(err);
  process.exit(1);
});
