import Koa from 'koa';
import Router from '@koa/router';

const app = new Koa();
const router = new Router();
const cachedQueries = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
async function readBody(req) {
  const chunks = [];
  for await (const chunk of req) chunks.push(Buffer.from(chunk));
  return Buffer.concat(chunks).toString('utf8');
}
router
  .get('/', (ctx) => { ctx.body = ''; })
  .get('/user/:id', (ctx) => { ctx.body = ctx.params.id; })
  .post('/user', (ctx) => { ctx.body = ''; })
  .get('/bench/plaintext', (ctx) => { ctx.type = 'text/plain'; ctx.body = 'Hello, World!'; })
  .post('/bench/json', async (ctx) => {
    const raw = await readBody(ctx.req);
    const parsed = raw ? JSON.parse(raw) : {};
    ctx.type = 'application/json';
    ctx.body = JSON.stringify(parsed);
  })
  .get('/bench/query', (ctx) => { ctx.type = 'text/plain'; ctx.body = String(ctx.query.seed ?? ''); })
  .get('/bench/path/:id', (ctx) => { ctx.type = 'text/plain'; ctx.body = ctx.params.id; })
  .get('/bench/cached/plaintext', (ctx) => { ctx.type = 'text/plain'; ctx.body = 'Hello, World!'; })
  .get('/bench/cached/query', (ctx) => {
    const value = cachedQueries.get(String(ctx.query.key ?? ''));
    if (value === undefined) { ctx.status = 404; ctx.body = ''; }
    else { ctx.type = 'text/plain'; ctx.body = value; }
  });
app.use(router.routes()).use(router.allowedMethods()).listen(3000, '0.0.0.0');
