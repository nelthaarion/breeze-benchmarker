import low from 'low-http-server';
import cero from '0http';
const {router,server}=cero({server:low()});
const cached=new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
function query(req,k){return new URL(req.url,'http://localhost').searchParams.get(k)??'';}
async function jsonBody(req){const chunks=[];for await(const chunk of req)chunks.push(Buffer.from(chunk));const raw=Buffer.concat(chunks).toString('utf8');return raw?JSON.stringify(JSON.parse(raw)):'{}';}
router.on('GET','/',(_q,r)=>r.end(''));
router.on('GET','/user/:id',(q,r)=>r.end(q.params.id));
router.on('POST','/user',(_q,r)=>r.end(''));
router.on('GET','/bench/plaintext',(_q,r)=>{r.setHeader('content-type','text/plain');r.end('Hello, World!');});
router.on('POST','/bench/json',async(q,r)=>{r.setHeader('content-type','application/json');r.end(await jsonBody(q));});
router.on('GET','/bench/query',(q,r)=>{r.setHeader('content-type','text/plain');r.end(query(q,'seed'));});
router.on('GET','/bench/path/:id',(q,r)=>{r.setHeader('content-type','text/plain');r.end(q.params.id);});
router.on('GET','/bench/cached/plaintext',(_q,r)=>{r.setHeader('content-type','text/plain');r.end('Hello, World!');});
router.on('GET','/bench/cached/query',(q,r)=>{const v=cached.get(query(q,'key'));if(v===undefined){r.statusCode=404;return r.end('');}r.setHeader('content-type','text/plain');r.end(v);});
server.listen(3000);
