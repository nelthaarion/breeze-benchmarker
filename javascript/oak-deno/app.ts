import { Application, Router } from '@oak/oak';
const app = new Application({ logErrors: false });
const route = new Router();
const cached = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
route.get('/', (ctx) => { ctx.response.body = ''; });
route.get('/user/:id', (ctx) => { ctx.response.body = ctx.params.id; });
route.post('/user', (ctx) => { ctx.response.body = ''; });
route.get('/bench/plaintext', (ctx) => { ctx.response.type='text/plain'; ctx.response.body='Hello, World!'; });
route.post('/bench/json', async (ctx) => { ctx.response.type='json'; ctx.response.body=await ctx.request.body.json(); });
route.get('/bench/query', (ctx) => { ctx.response.type='text/plain'; ctx.response.body=ctx.request.url.searchParams.get('seed') ?? ''; });
route.get('/bench/path/:id', (ctx) => { ctx.response.type='text/plain'; ctx.response.body=ctx.params.id; });
route.get('/bench/cached/plaintext', (ctx) => { ctx.response.type='text/plain'; ctx.response.body='Hello, World!'; });
route.get('/bench/cached/query', (ctx) => { ctx.response.type='text/plain'; const v=cached.get(ctx.request.url.searchParams.get('key') ?? ''); if(v===undefined){ctx.response.status=404;ctx.response.body='';}else ctx.response.body=v; });
app.use(route.routes());
export default {
  fetch: async (request: Request): Promise<Response> =>
    (await app.handle(request, undefined)) ?? new Response('', { status: 404 }),
};
