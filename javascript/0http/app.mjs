import cero from '0http';
const { router, server } = cero();
const cached = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
function query(req, key) { return new URL(req.url, 'http://localhost').searchParams.get(key) ?? ''; }
async function body(req) { const chunks=[]; for await (const chunk of req) chunks.push(Buffer.from(chunk)); const raw=Buffer.concat(chunks).toString('utf8'); return raw ? JSON.stringify(JSON.parse(raw)) : '{}'; }
router.on('GET','/',(_req,res)=>res.end(''));
router.on('GET','/user/:id',(req,res)=>res.end(req.params.id));
router.on('POST','/user',(_req,res)=>res.end(''));
router.on('GET','/bench/plaintext',(_req,res)=>{res.setHeader('content-type','text/plain');res.end('Hello, World!');});
router.on('POST','/bench/json',async(req,res)=>{res.setHeader('content-type','application/json');res.end(await body(req));});
router.on('GET','/bench/query',(req,res)=>{res.setHeader('content-type','text/plain');res.end(query(req,'seed'));});
router.on('GET','/bench/path/:id',(req,res)=>{res.setHeader('content-type','text/plain');res.end(req.params.id);});
router.on('GET','/bench/cached/plaintext',(_req,res)=>{res.setHeader('content-type','text/plain');res.end('Hello, World!');});
router.on('GET','/bench/cached/query',(req,res)=>{const v=cached.get(query(req,'key'));if(v===undefined){res.statusCode=404;return res.end('');}res.setHeader('content-type','text/plain');res.end(v);});
server.listen(3000,'0.0.0.0');
