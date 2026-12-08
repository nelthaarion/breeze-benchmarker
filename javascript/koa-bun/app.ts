import Koa from 'koa';
import Router from '@koa/router';
const app=new Koa(), router=new Router();
const cached=new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
async function readBody(req:NodeJS.ReadableStream){const chunks:Buffer[]=[];for await(const chunk of req)chunks.push(Buffer.from(chunk as any));const raw=Buffer.concat(chunks).toString('utf8');return raw?JSON.stringify(JSON.parse(raw)):'{}';}
router.get('/',(ctx)=>{ctx.body='';}).get('/user/:id',(ctx)=>{ctx.body=ctx.params.id;}).post('/user',(ctx)=>{ctx.body='';})
.get('/bench/plaintext',(ctx)=>{ctx.type='text/plain';ctx.body='Hello, World!';})
.post('/bench/json',async(ctx)=>{ctx.type='application/json';ctx.body=await readBody(ctx.req);})
.get('/bench/query',(ctx)=>{ctx.type='text/plain';ctx.body=String(ctx.query.seed ?? '');})
.get('/bench/path/:id',(ctx)=>{ctx.type='text/plain';ctx.body=ctx.params.id;})
.get('/bench/cached/plaintext',(ctx)=>{ctx.type='text/plain';ctx.body='Hello, World!';})
.get('/bench/cached/query',(ctx)=>{const v=cached.get(String(ctx.query.key ?? ''));if(v===undefined){ctx.status=404;ctx.body='';}else{ctx.type='text/plain';ctx.body=v;}});
app.use(router.routes()).use(router.allowedMethods()).listen(3000);
