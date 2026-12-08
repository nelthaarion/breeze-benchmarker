import { Router } from '@routejs/router';
import http from 'http';
const app=new Router();
const cached=new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
function query(req,k){return new URL(req.url,'http://localhost').searchParams.get(k)??'';}
async function jsonBody(req){const chunks=[];for await(const chunk of req)chunks.push(Buffer.from(chunk));const raw=Buffer.concat(chunks).toString('utf8');return raw?JSON.stringify(JSON.parse(raw)):'{}';}
app.get('/',(_q,r)=>r.end(''));
app.get('/user/:id',(q,r)=>r.end(q.params.id));
app.post('/user',(_q,r)=>r.end(''));
app.get('/bench/plaintext',(_q,r)=>{r.setHeader('content-type','text/plain');r.end('Hello, World!');});
app.post('/bench/json',async(q,r)=>{r.setHeader('content-type','application/json');r.end(await jsonBody(q));});
app.get('/bench/query',(q,r)=>{r.setHeader('content-type','text/plain');r.end(query(q,'seed'));});
app.get('/bench/path/:id',(q,r)=>{r.setHeader('content-type','text/plain');r.end(q.params.id);});
app.get('/bench/cached/plaintext',(_q,r)=>{r.setHeader('content-type','text/plain');r.end('Hello, World!');});
app.get('/bench/cached/query',(q,r)=>{const v=cached.get(query(q,'key'));if(v===undefined){r.statusCode=404;return r.end('');}r.setHeader('content-type','text/plain');r.end(v);});
app.use((_q,r)=>{r.statusCode=404;r.end('');});
http.createServer(app.handler()).listen(3000);
