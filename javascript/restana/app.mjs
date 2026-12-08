import restana from 'restana';

const service = restana({ disableResponseEvent: true });
const cachedQueries = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
async function readBody(req) {
  const chunks = [];
  for await (const chunk of req) chunks.push(Buffer.from(chunk));
  const raw = Buffer.concat(chunks).toString('utf8');
  return raw ? JSON.parse(raw) : {};
}
function query(req, key) { return new URL(req.url, 'http://localhost').searchParams.get(key) ?? ''; }
service.get('/', (_req, res) => res.send('', 200));
service.get('/user/:id', (req, res) => res.send(req.params.id));
service.post('/user', (_req, res) => res.send(200, ''));
service.get('/bench/plaintext', (_req, res) => res.send('Hello, World!', 200, {'content-type':'text/plain'}));
service.post('/bench/json', async (req, res) => res.send(JSON.stringify(await readBody(req)), 200, {'content-type':'application/json'}));
service.get('/bench/query', (req, res) => res.send(query(req,'seed'), 200, {'content-type':'text/plain'}));
service.get('/bench/path/:id', (req, res) => res.send(req.params.id, 200, {'content-type':'text/plain'}));
service.get('/bench/cached/plaintext', (_req, res) => res.send('Hello, World!', 200, {'content-type':'text/plain'}));
service.get('/bench/cached/query', (req, res) => { const value = cachedQueries.get(query(req,'key')); return value === undefined ? res.send('',404) : res.send(value,200,{'content-type':'text/plain'}); });
service.start(3000);
