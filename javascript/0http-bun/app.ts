import http from '0http-bun';
const {router}=http();
const cached=new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
function query(req:Request,k:string){return new URL(req.url).searchParams.get(k)??'';}
router.get('/',()=>new Response(''));
router.get('/user/:id',(req:any)=>new Response(req.params.id));
router.post('/user',()=>new Response(''));
router.get('/bench/plaintext',()=>new Response('Hello, World!',{headers:{'content-type':'text/plain'}}));
router.post('/bench/json',async(req:Request)=>new Response(JSON.stringify(await req.json().catch(()=>({}))),{headers:{'content-type':'application/json'}}));
router.get('/bench/query',(req:Request)=>new Response(query(req,'seed')));
router.get('/bench/path/:id',(req:any)=>new Response(req.params.id));
router.get('/bench/cached/plaintext',()=>new Response('Hello, World!'));
router.get('/bench/cached/query',(req:Request)=>{const v=cached.get(query(req,'key'));return v===undefined?new Response('',{status:404}):new Response(v);});
Bun.serve({port:3000,reusePort:true,fetch:router.fetch});
