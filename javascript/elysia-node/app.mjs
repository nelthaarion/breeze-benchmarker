import { Elysia } from 'elysia';
import { node } from '@elysiajs/node';
const cached=new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
new Elysia({adapter:node()})
.get('/','')
.get('/user/:id',({params})=>params.id)
.post('/user','')
.get('/bench/plaintext',({set})=>{set.headers['content-type']='text/plain';return 'Hello, World!';})
.post('/bench/json',({body,set})=>{set.headers['content-type']='application/json';return body??{};})
.get('/bench/query',({query})=>query.seed??'')
.get('/bench/path/:id',({params})=>params.id)
.get('/bench/cached/plaintext',()=>'Hello, World!')
.get('/bench/cached/query',({query,set})=>{const v=cached.get(String(query.key??''));if(v===undefined){set.status=404;return '';}return v;})
.listen({port:3000,reusePort:true});
