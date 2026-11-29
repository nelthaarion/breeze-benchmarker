import { server } from '@nifrajs/core/server';

const num = (v: unknown) => Number.parseInt(String(v), 10) || 0;
const JSON_INIT = { headers: { 'content-type': 'application/json' } };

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

function cachedQuery(name: string | null, rawAge: string | null): string {
  const age = num(rawAge);
  const key = (name ?? '') + '\0' + age;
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

const app = server();

app.get('/plaintext', (c: any) => c.text('Hello, World!', { headers: { 'content-type': 'text/plain; charset=utf-8' } }));
app.get('/json', (c: any) => c.text(JSON.stringify({ message: 'Hello, World!' }), JSON_INIT));
app.get('/query', (c: any) => {
  const q = new URL(c.req.url).searchParams;
  return c.text(JSON.stringify({ name: q.get('name'), age: num(q.get('age')) }), JSON_INIT);
});
app.get('/route/:id', (c: any) => c.text(JSON.stringify({ id: num(c.params.id) }), JSON_INIT));
app.post('/json', async (c: any) => {
  const b = (await c.req.json()) as { name: string; values: number[] };
  let sum = 0;
  for (let i = 0; i < b.values.length; i++) sum += b.values[i];
  return c.text(JSON.stringify({ name: b.name, count: b.values.length, sum }), JSON_INIT);
});
app.get('/headers', (c: any) => {
  const id = c.req.headers.get('x-bench-id') ?? '';
  return c.text(JSON.stringify({ id, name: c.req.headers.get('x-bench-name') ?? '' }), {
    headers: { 'content-type': 'application/json', 'x-echo-id': id },
  });
});
app.get('/cached-plaintext', (c: any) =>
  c.text(cachedPlaintext, { headers: { 'content-type': 'text/plain; charset=utf-8' } })
);
app.get('/cached-query', (c: any) => {
  // Hit or miss, the response body is the cached serialized JSON; on a miss it
  // is built exactly like /query builds it ({ name, age: num(age) }).
  const q = new URL(c.req.url).searchParams;
  return c.text(cachedQuery(q.get('name'), q.get('age')), JSON_INIT);
});

app.listen(Number(process.env.PORT || 8080), { reusePort: true });
