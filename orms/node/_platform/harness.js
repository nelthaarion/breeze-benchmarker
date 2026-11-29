'use strict';
// Platform-owned HTTP layer shared by every Node ORM (core `http` module, no framework).
// It parses the request, calls exactly one store method and writes the contract's JSON.
//
// store contract (create({url, poolSize}) resolves to an object with):
//   single(id)                  -> {id,name,email,country,age} | null
//   multiple(limit, offset)     -> [{id,name,email,country,age}]
//   complex(country, minViews)  -> [{id,title,views,author,commentCount}]
//   insert({name,email,country,age})  -> id
//   bulkInsert([{...}])         -> number of rows inserted
//   update(userId)              -> number of rows updated
//   remove(id)                  -> number of rows deleted
//   relations(userId)           -> {id,name,email,country,age,posts:[{id,title,comments:[{id,body}]}]} | null
const http = require('node:http');
const { runDirect } = require('./direct');
const queries = require('./queries.json');

/** Canonical statement (placeholders $1, $2, ...) of an ORM endpoint. ORMs that run a query through
 *  their raw-SQL facility must use this text; the engine verifies against PostgreSQL that every ORM
 *  executes the same queries. */
function sql(endpoint, name) {
  const s = (queries.endpoints[endpoint] || []).find((q) => q.name === name);
  if (!s) throw new Error(`unknown canonical query ${endpoint}/${name}`);
  return s.sql;
}

/** $1, $2, ... -> ? (canonical SQL uses each parameter once, in order). */
const qmarks = (text) => text.replace(/\$\d+/g, '?');

const int = (v, d) => {
  const n = Number.parseInt(v, 10);
  return Number.isFinite(n) ? n : d;
};

function send(res, status, obj) {
  const body = JSON.stringify(obj);
  res.writeHead(status, { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(body) });
  res.end(body);
}

async function readJSON(req) {
  const chunks = [];
  for await (const c of req) chunks.push(c);
  return JSON.parse(Buffer.concat(chunks).toString('utf8') || '{}');
}

const notFound = (res) => send(res, 404, { error: 'not found' });

async function run(create) {
  const store = await create({ url: process.env.DATABASE_URL, poolSize: int(process.env.DB_POOL_SIZE, 10) });

  let directBusy = false;
  const routes = {
    'GET /orm/single': async (q, req, res) => {
      const u = await store.single(int(q.get('id'), 0));
      return u ? send(res, 200, u) : notFound(res);
    },
    'GET /orm/multiple': async (q, req, res) => {
      let limit = int(q.get('limit'), 20);
      if (limit < 1 || limit > 100) limit = 20;
      send(res, 200, { items: await store.multiple(limit, Math.max(int(q.get('offset'), 0), 0)) });
    },
    'GET /orm/complex': async (q, req, res) => {
      const rows = await store.complex(q.get('country') || '', int(q.get('min_views'), 900));
      send(res, 200, {
        items: rows.map((r) => ({ post_id: r.id, title: r.title, views: r.views, author: r.author, comment_count: r.commentCount })),
      });
    },
    'POST /orm/insert': async (q, req, res) => {
      const b = await readJSON(req);
      send(res, 201, { id: await store.insert({ name: b.name, email: b.email, country: b.country, age: b.age }) });
    },
    'POST /orm/bulk-insert': async (q, req, res) => {
      const b = await readJSON(req);
      const users = (b.users || []).map((u) => ({ name: u.name, email: u.email, country: u.country, age: u.age }));
      send(res, 201, { inserted: await store.bulkInsert(users) });
    },
    'PUT /orm/update': async (q, req, res) => {
      const b = await readJSON(req);
      send(res, 200, { updated: await store.update(int(b.user_id, 0)) });
    },
    'DELETE /orm/delete': async (q, req, res) => {
      send(res, 200, { deleted: await store.remove(int(q.get('id'), 0)) });
    },
    'GET /orm/relations': async (q, req, res) => {
      const u = await store.relations(int(q.get('user_id'), 0));
      return u ? send(res, 200, u) : notFound(res);
    },
  };

  const server = http.createServer(async (req, res) => {
    try {
      const url = new URL(req.url, 'http://localhost');
      if (req.method === 'POST' && url.pathname === '/_bench/run') {
        if (directBusy) return send(res, 409, {error: 'direct run already active'});
        directBusy = true;
        let cancelled = false;
        res.on('close', () => { if (!res.writableEnded) cancelled = true; });
        try { return send(res, 200, await runDirect(store, await readJSON(req), () => cancelled)); }
        finally { directBusy = false; }
      }
      const handler = routes[`${req.method} ${url.pathname}`];
      if (!handler) {
        res.writeHead(404);
        res.end('not found');
        return;
      }
      await handler(url.searchParams, req, res);
    } catch (err) {
      console.error(err);
      if (!res.headersSent) send(res, 500, { error: String((err && err.message) || err) });
    }
  });
  server.keepAliveTimeout = 65000; // Node's 5 s default would drop idle benchmark connections
  server.listen(int(process.env.PORT, 8080), '0.0.0.0');
}

module.exports = { run, sql, qmarks };
