const cached = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
const server = Bun.serve({
  hostname: '0.0.0.0', port: 3000, reusePort: true, development: false,
  routes: {
    '/': () => new Response(''),
    '/user': { POST: () => new Response('') },
    '/user/:id': ({ params }) => new Response(params.id),
    '/bench/plaintext': () => new Response('Hello, World!', { headers: {'content-type':'text/plain'} }),
    '/bench/json': { POST: async (req) => new Response(JSON.stringify(await req.json().catch(() => ({}))), { headers: {'content-type':'application/json'} }) },
    '/bench/query': (req) => new Response(new URL(req.url).searchParams.get('seed') ?? ''),
    '/bench/path/:id': ({ params }) => new Response(params.id),
    '/bench/cached/plaintext': () => new Response('Hello, World!'),
    '/bench/cached/query': (req) => { const value=cached.get(new URL(req.url).searchParams.get('key') ?? ''); return value === undefined ? new Response('',{status:404}) : new Response(value); }
  }
});
