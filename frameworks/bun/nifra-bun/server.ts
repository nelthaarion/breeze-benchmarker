import { server } from '@nifrajs/core/server';

const TAGS = ['a', 'b', 'c'];
const num = (v: unknown) => Number.parseInt(String(v), 10) || 0;
const JSON_INIT = { headers: { 'content-type': 'application/json' } };

const app = server({ port: Number(process.env.PORT || 8080), hostname: '0.0.0.0', reusePort: true });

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
app.get('/large-json', (c: any) => {
  const q = new URL(c.req.url).searchParams;
  let n = Number.parseInt(q.get('n') ?? '', 10);
  const seed = num(q.get('seed'));
  if (!(n >= 0 && n <= 1000000)) n = 0;
  const items = new Array(n);
  for (let i = 0; i < n; i++) items[i] = { id: i, name: `item-${i}`, value: seed + 2 * i, tags: TAGS };
  return c.text(JSON.stringify(items), JSON_INIT);
});

app.listen();
