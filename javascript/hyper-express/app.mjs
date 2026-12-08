import HyperExpress from 'hyper-express';

const app = new HyperExpress.Server();
const cachedQueries = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
function query(req, key) { return new URL(req.url, 'http://localhost').searchParams.get(key) ?? ''; }
app.get('/', (_req, res) => res.send(''));
app.get('/user/:id', (req, res) => res.send(req.path_parameters.id));
app.post('/user', (_req, res) => res.send(''));
app.get('/bench/plaintext', (_req, res) => res.type('text/plain').send('Hello, World!'));
app.post('/bench/json', async (req, res) => { const body = await req.json(); res.type('application/json').send(JSON.stringify(body ?? {})); });
app.get('/bench/query', (req, res) => res.type('text/plain').send(query(req,'seed')));
app.get('/bench/path/:id', (req, res) => res.type('text/plain').send(req.path_parameters.id));
app.get('/bench/cached/plaintext', (_req, res) => res.type('text/plain').send('Hello, World!'));
app.get('/bench/cached/query', (req, res) => { const value = cachedQueries.get(query(req,'key')); if (value === undefined) return res.status(404).send(''); res.type('text/plain').send(value); });
await app.listen(3000, '0.0.0.0');
