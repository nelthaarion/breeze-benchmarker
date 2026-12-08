import polkadot from 'polkadot';
const cached = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
async function readJson(req) { const chunks=[]; for await(const chunk of req) chunks.push(Buffer.from(chunk)); const raw=Buffer.concat(chunks).toString('utf8'); return raw?JSON.stringify(JSON.parse(raw)):'{}'; }
polkadot(async (req,res) => {
  const url = new URL(req.url, 'http://localhost');
  if (req.method==='GET' && url.pathname==='/') return res.end('');
  if (req.method==='GET' && /^\/user\/[^/]+$/i.test(url.pathname)) return res.end(decodeURIComponent(url.pathname.slice(6)));
  if (req.method==='POST' && url.pathname==='/user') return res.end('');
  if (req.method==='GET' && url.pathname==='/bench/plaintext') {res.setHeader('content-type','text/plain');return res.end('Hello, World!');}
  if (req.method==='POST' && url.pathname==='/bench/json') {res.setHeader('content-type','application/json');return res.end(await readJson(req));}
  if (req.method==='GET' && url.pathname==='/bench/query') {res.setHeader('content-type','text/plain');return res.end(url.searchParams.get('seed')??'');}
  if (req.method==='GET' && /^\/bench\/path\/[^/]+$/.test(url.pathname)) {res.setHeader('content-type','text/plain');return res.end(url.pathname.split('/').pop());}
  if (req.method==='GET' && url.pathname==='/bench/cached/plaintext') {res.setHeader('content-type','text/plain');return res.end('Hello, World!');}
  if (req.method==='GET' && url.pathname==='/bench/cached/query') {const v=cached.get(url.searchParams.get('key')??'');if(v===undefined){res.statusCode=404;return res.end('');}res.setHeader('content-type','text/plain');return res.end(v);}
  res.statusCode=404;res.end('');
}).listen(3000);
