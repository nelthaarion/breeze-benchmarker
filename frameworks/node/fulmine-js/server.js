'use strict';
const express = require('fulmine.js');

const num = (v) => Number.parseInt(v, 10) || 0;
function sumValues(b) {
  let sum = 0;
  for (let i = 0; i < b.values.length; i++) sum += b.values[i];
  return { name: b.name, count: b.values.length, sum };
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

app.listen(Number(process.env.PORT || 8080));
