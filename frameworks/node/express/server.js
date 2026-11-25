'use strict';
const express = require('express');

const app = express();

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


app.listen(Number(process.env.PORT || 8080), '0.0.0.0');
