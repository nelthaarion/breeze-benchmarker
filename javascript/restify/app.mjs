import restify from 'restify';

const server = restify.createServer();
const cachedQueries = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
server.use(restify.plugins.queryParser());
server.use(restify.plugins.bodyParser());
server.get('/', (_req, res, next) => { res.end(''); return next(); });
server.get('/user/:id', (req, res, next) => { res.end(req.params.id); return next(); });
server.post('/user', (_req, res, next) => { res.end(''); return next(); });
server.get('/bench/plaintext', (_req, res, next) => { res.setHeader('content-type','text/plain'); res.end('Hello, World!'); return next(); });
server.post('/bench/json', (req, res, next) => { res.setHeader('content-type','application/json'); res.end(JSON.stringify(req.body ?? {})); return next(); });
server.get('/bench/query', (req, res, next) => { res.setHeader('content-type','text/plain'); res.end(String(req.query.seed ?? '')); return next(); });
server.get('/bench/path/:id', (req, res, next) => { res.setHeader('content-type','text/plain'); res.end(req.params.id); return next(); });
server.get('/bench/cached/plaintext', (_req, res, next) => { res.setHeader('content-type','text/plain'); res.end('Hello, World!'); return next(); });
server.get('/bench/cached/query', (req, res, next) => {
  const value = cachedQueries.get(String(req.query.key ?? ''));
  if (value === undefined) { res.send(404, ''); return next(); }
  res.setHeader('content-type','text/plain'); res.end(value); return next();
});
server.listen(3000, '0.0.0.0');
