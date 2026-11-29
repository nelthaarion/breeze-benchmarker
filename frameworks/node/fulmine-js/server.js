'use strict';
const express = require('fulmine.js');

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

const app = express();
app.use(express.json());

app.get('/plaintext', (req, res) => {
  res.set('Content-Type', 'text/plain; charset=utf-8');
  res.send('Hello, World!');
});
app.get('/json', (req, res) => res.json({ message: 'Hello, World!' }));
app.get('/query', (req, res) => res.json({ name: req.query.name, age: num(req.query.age) }));
app.get('/route/:id', (req, res) => res.json({ id: num(req.params.id) }));
app.post('/json', (req, res) => res.json(sumValues(req.body)));
app.get('/headers', (req, res) => {
  const id = req.get('x-bench-id');
  res.set('X-Echo-Id', id);
  res.json({ id, name: req.get('x-bench-name') });
});

app.get('/cached-plaintext', (req, res) => {
  res.set('Content-Type', 'text/plain; charset=utf-8');
  res.send(cachedPlaintext);
});

app.get('/cached-query', (req, res) => {
  // Hit or miss, the response body is the cached serialized JSON; on a miss it
  // is built exactly like /query builds it ({ name, age: num(age) }).
  res.set('Content-Type', 'application/json');
  res.send(cachedQuery(req.query.name, req.query.age));
});

app.listen(Number(process.env.PORT || 8080));
