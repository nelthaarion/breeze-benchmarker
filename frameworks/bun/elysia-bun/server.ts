import { Elysia } from 'elysia';

const TAGS = ['a', 'b', 'c'];
const num = (v: unknown) => Number.parseInt(String(v), 10) || 0;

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
  .get('/large-json', ({ query }) => {
    let n = Number.parseInt(String(query.n), 10);
    const seed = num(query.seed);
    if (!(n >= 0 && n <= 1000000)) n = 0;
    const items = new Array(n);
    for (let i = 0; i < n; i++) items[i] = { id: i, name: `item-${i}`, value: seed + 2 * i, tags: TAGS };
    return items;
  })
  .listen({ port: Number(process.env.PORT || 8080), hostname: '0.0.0.0', reusePort: true });
