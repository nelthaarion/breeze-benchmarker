'use strict';
const express = require('express');

const app = express();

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

app.get('/plaintext', (req, res) => {
  res.type('text/plain').send('Hello, World!');
});

app.get('/json', (req, res) => {
  res.json({ message: 'Hello, World!' });
});

app.get('/query', (req, res) => {
  res.json({ name: req.query.name, age: Number(req.query.age) });
});

app.get('/route/:id', (req, res) => {
  res.json({ id: Number(req.params.id) });
});

app.post('/json', express.json(), (req, res) => {
  const { name, values } = req.body;
  let sum = 0;
  for (let i = 0; i < values.length; i++) sum += values[i];
  res.json({ name, count: values.length, sum });
});

app.get('/headers', (req, res) => {
  const id = req.get('X-Bench-Id');
  res.set('X-Echo-Id', id);
  res.json({ id, name: req.get('X-Bench-Name') });
});

app.get('/cached-plaintext', (req, res) => {
  res.type('text/plain').send(cachedPlaintext);
});

app.get('/cached-query', (req, res) => {
  // Hit or miss, the response body is the cached serialized JSON; on a miss it
  // is built exactly like /query builds it ({ name, age: Number(age) }).
  res.type('application/json').send(cachedQuery(req.query.name, req.query.age));
});


app.listen(Number(process.env.PORT || 8080), '0.0.0.0');
