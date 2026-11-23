'use strict';

const TAGS = ['a', 'b', 'c'];
const num = (v) => Number.parseInt(v, 10) || 0;
function large(nRaw, seedRaw) {
  let n = Number.parseInt(nRaw, 10);
  const seed = num(seedRaw);
  if (!(n >= 0 && n <= 1000000)) n = 0;
  const items = new Array(n);
  for (let i = 0; i < n; i++) items[i] = { id: i, name: `item-${i}`, value: seed + 2 * i, tags: TAGS };
  return items;
}
function sumValues(b) {
  let sum = 0;
  for (let i = 0; i < b.values.length; i++) sum += b.values[i];
  return { name: b.name, count: b.values.length, sum };
}

(async () => {
  const { createApp } = await import('@morojs/moro');
  const app = await createApp({
    server: {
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
  app.get('/large-json').handler((req) => large(req.query.n, req.query.seed));

  app.listen();
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
