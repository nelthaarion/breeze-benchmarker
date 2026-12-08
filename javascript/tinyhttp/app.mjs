import { App } from '@tinyhttp/app';

const app = new App();
const cachedQueries = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
async function readBody(req) {
  const chunks = [];
  for await (const chunk of req) chunks.push(Buffer.from(chunk));
  const raw = Buffer.concat(chunks).toString('utf8');
  return raw ? JSON.parse(raw) : {};
}
function query(req, key) { return new URL(req.url, 'http://localhost').searchParams.get(key) ?? ''; }
app
  .get('/', (_req, res) => res.send(''))
  .get('/user/:id', (req, res) => res.send(String(req.params.id)))
  .post('/user', (_req, res) => res.end(''))
  .get('/bench/plaintext', (_req, res) => res.setHeader('content-type','text/plain').send('Hello, World!'))
  .post('/bench/json', async (req, res) => { const body = await readBody(req); res.setHeader('content-type','application/json').send(JSON.stringify(body)); })
  .get('/bench/query', (req, res) => res.setHeader('content-type','text/plain').send(query(req,'seed')))
  .get('/bench/path/:id', (req, res) => res.setHeader('content-type','text/plain').send(String(req.params.id)))
  .get('/bench/cached/plaintext', (_req, res) => res.setHeader('content-type','text/plain').send('Hello, World!'))
  .get('/bench/cached/query', (req, res) => { const value = cachedQueries.get(query(req,'key')); if (value === undefined) return res.status(404).send(''); res.setHeader('content-type','text/plain').send(value); })
  .listen(3000, '0.0.0.0');
