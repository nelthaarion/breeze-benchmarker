'use strict';
const Fastify = require('fastify');

const app = Fastify({ logger: false });
const TAGS = ['a', 'b', 'c'];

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

app.get('/large-json', async (req) => {
  let n = parseInt(req.query.n, 10);
  const seed = parseInt(req.query.seed, 10) || 0;
  if (!(n >= 0 && n <= 1000000)) n = 0;
  const items = new Array(n);
  for (let i = 0; i < n; i++) items[i] = { id: i, name: `item-${i}`, value: seed + 2 * i, tags: TAGS };
  return items;
});

app.listen({ port: Number(process.env.PORT || 8080), host: '0.0.0.0' }).catch((err) => {
  console.error(err);
  process.exit(1);
});
