'use strict';
const express = require('express');

const app = express();
const TAGS = ['a', 'b', 'c'];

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

app.get('/large-json', (req, res) => {
  let n = parseInt(req.query.n, 10);
  const seed = parseInt(req.query.seed, 10) || 0;
  if (!(n >= 0 && n <= 1000000)) n = 0;
  const items = new Array(n);
  for (let i = 0; i < n; i++) items[i] = { id: i, name: `item-${i}`, value: seed + 2 * i, tags: TAGS };
  res.json(items);
});

app.listen(Number(process.env.PORT || 8080), '0.0.0.0');
