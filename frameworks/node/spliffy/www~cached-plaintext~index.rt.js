// The complete plaintext payload, prepared at startup and kept in memory; the
// /cached-plaintext handler only replays it.
const cachedPlaintext = 'Hello, World!';

export default {
  GET: () => ({ statusCode: 200, headers: { 'content-type': 'text/plain; charset=utf-8' }, body: cachedPlaintext }),
};
