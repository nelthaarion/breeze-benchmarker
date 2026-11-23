'use strict';
const engine = require('@morojs/engine');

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

const GET = 0;
const POST = 1;
const JSON_HEADERS = { 'content-type': 'application/json' };
const send = (reqId, status, headers, body) => engine.respond(reqId, status, headers, body);
const json = (reqId, value, extra) => send(reqId, 200, extra ? { ...JSON_HEADERS, ...extra } : JSON_HEADERS, JSON.stringify(value));

engine.serve(
  {
    onRequest(reqId, methodIdx, path, query, headers, body) {
      const q = new URLSearchParams(query || '');
      if (methodIdx === GET) {
        if (path === '/plaintext') return send(reqId, 200, { 'content-type': 'text/plain; charset=utf-8' }, 'Hello, World!');
        if (path === '/json') return json(reqId, { message: 'Hello, World!' });
        if (path === '/query') return json(reqId, { name: q.get('name'), age: num(q.get('age')) });
        if (path === '/headers') {
          const id = headers['x-bench-id'];
          return json(reqId, { id, name: headers['x-bench-name'] }, { 'x-echo-id': id });
        }
        if (path === '/large-json') return json(reqId, large(q.get('n'), q.get('seed')));
        if (path.startsWith('/route/') && path.length > 7 && !path.includes('/', 7)) return json(reqId, { id: num(path.slice(7)) });
      } else if (methodIdx === POST && path === '/json') {
        try {
          return json(reqId, sumValues(JSON.parse(body)));
        } catch (e) {
          return send(reqId, 400, null, null);
        }
      }
      return send(reqId, 404, null, null);
    },
    onAborted() {},
    onWritable() {},
  },
  { port: Number(process.env.PORT || 8080), reusePort: true }
);
