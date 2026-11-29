import { Elysia } from 'elysia';

const num = (v: unknown) => Number.parseInt(String(v), 10) || 0;

// The complete plaintext payload, prepared at startup and kept in memory; the
// /cached-plaintext handler only replays it.
const cachedPlaintext = 'Hello, World!';

// Bounded in-memory cache of complete serialized JSON responses, keyed by every
// input the response depends on (the exact name and the parsed age, the same two
// parameters /query reads). A Map keeps insertion order: a hit is refreshed
// (delete + set) and the oldest entry is evicted at capacity, which bounds
// memory; the benchmark's ~256-key working set never reaches it. The platform's
// Bun launcher spawns one process per CPU, so this cache is single-threaded and
// needs no lock.
const queryCache = new Map<string, string>();
const QUERY_CACHE_CAP = 8192;

function cachedQuery(name: unknown, rawAge: unknown): string {
  const age = num(rawAge);
  const key = String(name) + '\0' + age;
  const hit = queryCache.get(key);
  if (hit !== undefined) {
    queryCache.delete(key);
    queryCache.set(key, hit); // refresh recency
    return hit;
  }
  const body = JSON.stringify({ name, age });
  queryCache.set(key, body);
  if (queryCache.size > QUERY_CACHE_CAP) {
    queryCache.delete(queryCache.keys().next().value as string); // evict the oldest entry
  }
  return body;
}

new Elysia()
  .get('/plaintext', ({ set }) => {
    set.headers['content-type'] = 'text/plain; charset=utf-8';
    return 'Hello, World!';
  })
  .get('/json', () => ({ message: 'Hello, World!' }))
  .get('/query', ({ query }) => ({ name: query.name, age: num(query.age) }))
  .get('/route/:id', ({ params }) => ({ id: num(params.id) }))
  .post('/json', ({ body }) => {
    const b = body as { name: string; values: number[] };
    let sum = 0;
    for (let i = 0; i < b.values.length; i++) sum += b.values[i];
    return { name: b.name, count: b.values.length, sum };
  })
  .get('/headers', ({ headers, set }) => {
    const id = headers['x-bench-id'];
    set.headers['x-echo-id'] = id;
    return { id, name: headers['x-bench-name'] };
  })
  .get('/cached-plaintext', ({ set }) => {
    set.headers['content-type'] = 'text/plain; charset=utf-8';
    return cachedPlaintext;
  })
  .get('/cached-query', ({ query, set }) => {
    // Hit or miss, the response body is the cached serialized JSON; on a miss
    // it is built exactly like /query builds it ({ name, age: num(age) }).
    set.headers['content-type'] = 'application/json';
    return cachedQuery(query.name, query.age);
  })
  .listen({ port: Number(process.env.PORT || 8080), hostname: '0.0.0.0', reusePort: true });
