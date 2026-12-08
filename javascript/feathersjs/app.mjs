import feathers from '@feathersjs/feathers';
import express from '@feathersjs/express';

const app = express(feathers());
const cached = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
app.set('etag', false);
app.use(express.json());
app.get('/', (_req,res)=>res.send(''));
app.get('/user/:id',(req,res)=>res.send(req.params.id));
app.post('/user',(_req,res)=>res.send(''));
app.get('/bench/plaintext',(_req,res)=>res.type('text/plain').send('Hello, World!'));
app.post('/bench/json',(req,res)=>res.type('application/json').send(JSON.stringify(req.body??{})));
app.get('/bench/query',(req,res)=>res.type('text/plain').send(String(req.query.seed??'')));
app.get('/bench/path/:id',(req,res)=>res.type('text/plain').send(req.params.id));
app.get('/bench/cached/plaintext',(_req,res)=>res.type('text/plain').send('Hello, World!'));
app.get('/bench/cached/query',(req,res)=>{const v=cached.get(String(req.query.key??''));if(v===undefined)return res.status(404).end();res.type('text/plain').send(v);});
app.listen(3000,'0.0.0.0');
