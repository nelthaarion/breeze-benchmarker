import { Hono } from 'hono';
import { serve } from '@hono/node-server';

const app = new Hono();
const cached = new Map([['abcdefgh','abcdefgh'],['ijklmnop','ijklmnop'],['qrstuvwx','qrstuvwx']]);
app.get('/', (c) => c.text(''));
app.get('/user/:id', (c) => c.text(c.req.param('id')));
app.post('/user', (c) => c.text(''));
app.get('/bench/plaintext', (c) => c.text('Hello, World!'));
app.post('/bench/json', async (c) => c.json(await c.req.json().catch(() => ({}))));
app.get('/bench/query', (c) => c.text(c.req.query('seed') ?? ''));
app.get('/bench/path/:id', (c) => c.text(c.req.param('id')));
app.get('/bench/cached/plaintext', (c) => c.text('Hello, World!'));
app.get('/bench/cached/query', (c) => { const value = cached.get(c.req.query('key') ?? ''); return value === undefined ? c.text('',404) : c.text(value); });
serve({ fetch: app.fetch, port: 3000, hostname: '0.0.0.0' });
