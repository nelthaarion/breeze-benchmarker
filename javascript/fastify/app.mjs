import fastify from 'fastify';

const app = fastify();
const cachedQueries = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);

app.get('/', async () => '');
app.get('/user/:id', async (request) => request.params.id);
app.post('/user', async () => '');

app.get('/bench/plaintext', async (_request, reply) => reply.type('text/plain').send('Hello, World!'));
app.post('/bench/json', async (request, reply) => reply.type('application/json').send(request.body ?? {}));
app.get('/bench/query', async (request, reply) => reply.type('text/plain').send(String(request.query.seed ?? '')));
app.get('/bench/path/:id', async (request, reply) => reply.type('text/plain').send(request.params.id));
app.get('/bench/cached/plaintext', async (_request, reply) => reply.type('text/plain').send('Hello, World!'));
app.get('/bench/cached/query', async (request, reply) => {
  const value = cachedQueries.get(String(request.query.key ?? ''));
  if (value === undefined) return reply.code(404).send('');
  return reply.type('text/plain').send(value);
});

app.listen({ port: 3000, host: '0.0.0.0' }).catch((err) => { app.log.error(err); process.exit(1); });
