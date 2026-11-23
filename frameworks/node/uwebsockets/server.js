'use strict';
const uWS = require('uWebSockets.js');
uWS._cfg('silent');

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

const port = Number(process.env.PORT || 8080);
const JSON_TYPE = 'application/json';
const app = uWS.App();

function reply(res, type, body, extra) {
  res.cork(() => {
    res.writeStatus('200 OK');
    res.writeHeader('Content-Type', type);
    if (extra) res.writeHeader('X-Echo-Id', extra);
    res.end(body);
  });
}
const params = (req) => new URLSearchParams(req.getQuery() || '');

app.get('/plaintext', (res) => reply(res, 'text/plain; charset=utf-8', 'Hello, World!'));
app.get('/json', (res) => reply(res, JSON_TYPE, JSON.stringify({ message: 'Hello, World!' })));
app.get('/query', (res, req) => {
  const q = params(req);
  reply(res, JSON_TYPE, JSON.stringify({ name: q.get('name'), age: num(q.get('age')) }));
});
app.get('/route/:id', (res, req) => reply(res, JSON_TYPE, JSON.stringify({ id: num(req.getParameter(0)) })));
app.get('/headers', (res, req) => {
  const id = req.getHeader('x-bench-id');
  reply(res, JSON_TYPE, JSON.stringify({ id, name: req.getHeader('x-bench-name') }), id);
});
app.get('/large-json', (res, req) => {
  const q = params(req);
  reply(res, JSON_TYPE, JSON.stringify(large(q.get('n'), q.get('seed'))));
});
app.post('/json', (res) => {
  let buf = Buffer.alloc(0);
  res.onAborted(() => {});
  res.onData((chunk, last) => {
    buf = Buffer.concat([buf, Buffer.from(chunk)]);
    if (!last) return;
    try {
      reply(res, JSON_TYPE, JSON.stringify(sumValues(JSON.parse(buf.toString()))));
    } catch (e) {
      res.cork(() => res.writeStatus('400 Bad Request').end());
    }
  });
});
app.any('/*', (res) => res.cork(() => res.writeStatus('404 Not Found').end()));

app.listen(port, (token) => {
  if (!token) {
    console.error(`Failed to listen on port ${port}`);
    process.exit(1);
  }
});

