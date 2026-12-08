import Hapi from '@hapi/hapi';

const server = Hapi.server({ host: '0.0.0.0', port: 3000 });
const cachedQueries = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
server.route([
  { method: 'GET', path: '/', handler: () => '' },
  { method: 'GET', path: '/user/{id}', handler: (request) => request.params.id },
  { method: 'POST', path: '/user', handler: () => '' },
  { method: 'GET', path: '/bench/plaintext', handler: (_req, h) => h.response('Hello, World!').type('text/plain') },
  { method: 'POST', path: '/bench/json', handler: (request, h) => h.response(request.payload ?? {}).type('application/json') },
  { method: 'GET', path: '/bench/query', handler: (request, h) => h.response(String(request.query.seed ?? '')).type('text/plain') },
  { method: 'GET', path: '/bench/path/{id}', handler: (request, h) => h.response(request.params.id).type('text/plain') },
  { method: 'GET', path: '/bench/cached/plaintext', handler: (_req, h) => h.response('Hello, World!').type('text/plain') },
  { method: 'GET', path: '/bench/cached/query', handler: (request, h) => {
    const value = cachedQueries.get(String(request.query.key ?? ''));
    return value === undefined ? h.response('').code(404) : h.response(value).type('text/plain');
  }}
]);
async function start() {
  try { await server.start(); } catch (err) { console.error(err); process.exit(1); }
}
start();
