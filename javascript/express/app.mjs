import express from 'express';

const app = express();
const cachedQueries = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
app.disable('etag');
app.disable('x-powered-by');
app.use(express.json());

app.get('/', (_req, res) => res.send(''));
app.get('/user/:id', (req, res) => res.send(req.params.id));
app.post('/user', (_req, res) => res.send(''));

app.get('/bench/plaintext', (_req, res) => res.type('text/plain').send('Hello, World!'));
app.post('/bench/json', (req, res) => res.type('application/json').send(JSON.stringify(req.body ?? {})));
app.get('/bench/query', (req, res) => res.type('text/plain').send(String(req.query.seed ?? '')));
app.get('/bench/path/:id', (req, res) => res.type('text/plain').send(req.params.id));
app.get('/bench/cached/plaintext', (_req, res) => res.type('text/plain').send('Hello, World!'));
app.get('/bench/cached/query', (req, res) => {
  const value = cachedQueries.get(String(req.query.key ?? ''));
  if (value === undefined) return res.status(404).end();
  res.type('text/plain').send(value);
});

app.listen(3000, '0.0.0.0');
