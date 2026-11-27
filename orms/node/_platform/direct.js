'use strict';
// One control request drives direct Store calls; no per-operation HTTP or JSON body parsing.
const { performance } = require('node:perf_hooks');
const LOG = Math.log(1.01), BUCKETS = 2048;
const countries = ['NL', 'US', 'DE', 'FR', 'GB'];
function random(seed, seq) {
  let x = ((seed >>> 0) ^ Math.imul((seq + 1) >>> 0, 2654435761)) >>> 0;
  if (!x) x = 1;
  return n => { x ^= x << 13; x ^= x >>> 17; x ^= x << 5; return (x >>> 0) % n; };
}
function operation(store, c, seq) {
  const rnd = random(c.seed, seq), id = 1 + rnd(10000);
  switch (c.endpoint) {
    case 'orm_single': return async () => {
      const u = await store.single(id);
      if (!u || u.id !== id || u.name !== `User ${id}` || u.email !== `user${id}@example.com` || u.country !== countries[id % 5] || u.age !== 18 + id % 60) throw Error('single returned incorrect user');
    };
    case 'orm_multiple': {
      const off = 1 + rnd(9979);
      return async () => { const us = await store.multiple(20, off); if (us.length !== 20 || us.some((u, n) => u.id !== off + n + 1)) throw Error('multiple ordering/shape mismatch'); };
    }
    case 'orm_complex': {
      const country = countries[rnd(5)], views = 800 + rnd(151);
      return async () => { const rows = await store.complex(country, views); if (rows.length !== 20) throw Error('complex shape mismatch'); };
    }
    case 'orm_relations': return async () => { const u = await store.relations(id); if (!u || u.id !== id || u.posts.length !== 10) throw Error('relations shape mismatch'); };
    case 'orm_insert':
    case 'orm_bulk_insert': {
      const n = c.endpoint === 'orm_insert' ? 1 : 10;
      const us = Array.from({length: n}, (_, j) => ({name: `bench-${seq}`, email: `${c.nonce}-${seq}-${j}@example.com`, country: countries[rnd(5)], age: 18 + rnd(60)}));
      return n === 1 ? async () => { if (await store.insert(us[0]) <= 10000) throw Error('insert did not return a new id'); }
        : async () => { if (await store.bulkInsert(us) !== 10) throw Error('bulk insert affected wrong row count'); };
    }
    case 'orm_update': return async () => { if (await store.update(id) !== 10) throw Error('update affected wrong row count'); };
    case 'orm_delete':
      if (seq >= c.scratch_rows) throw Error('scratch rows exhausted; refusing to reuse deleted ids');
      return async () => { if (await store.remove(seq + 1) !== 1) throw Error('delete affected wrong row count'); };
    default: throw Error(`unknown direct endpoint ${c.endpoint}`);
  }
}
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
async function runDirect(store, c, cancelled = () => false) {
  for (const key of ['duration_ms', 'concurrency', 'rate', 'seed', 'scratch_rows']) if (!Number.isInteger(c[key])) throw Error(`invalid ${key}`);
  if (c.duration_ms < 1 || c.duration_ms > 600000 || c.concurrency < 1 || c.concurrency > 1024 || c.rate < 0 || c.rate > 10000000 || typeof c.nonce !== 'string' || c.nonce.length > 100) throw Error('invalid direct benchmark settings');
  operation(store, c, 0);
  const hist = new Float64Array(BUCKETS);
  let ticket = 0, operations = 0, errors = 0, sum = 0, lag = 0, first = '';
  const wallStart = Date.now(), start = performance.now(), deadline = start + c.duration_ms;
  async function worker() {
    // The periodic yield also bounds overhead of immediately-resolving stores and fake tests.
    let loops = 0;
    while (!cancelled() && performance.now() < deadline) {
      const seq = ticket++;
      const due = c.rate > 0 ? start + seq * 1000 / c.rate : performance.now();
      if (due >= deadline) return;
      while (performance.now() < due && !cancelled()) await sleep(Math.min(due - performance.now(), 25));
      if (cancelled() || performance.now() >= deadline) return;
      let op;
      try { op = operation(store, c, seq); }
      catch (e) { operations++; errors++; first ||= String(e.message || e); return; }
      const t = performance.now(), origin = c.rate > 0 ? due : t;
      lag = Math.max(lag, (t - origin) * 1000);
      try {
        await op();
        const us = (performance.now() - origin) * 1000;
        const bucket = Math.min(BUCKETS - 1, Math.max(0, Math.ceil(Math.log(Math.max(1, us)) / LOG)));
        hist[bucket]++; sum += us;
      } catch (e) { errors++; first ||= String(e.message || e); }
      operations++;
      if (++loops % 256 === 0) await new Promise(resolve => setImmediate(resolve));
    }
  }
  await Promise.all(Array.from({length: c.concurrency}, worker));
  const end = performance.now();
  if (cancelled()) throw Error('direct run cancelled');
  const successes = operations - errors;
  function percentile(p) {
    if (!successes) return 0;
    const rank = Math.ceil(p * successes); let count = 0;
    for (let b = 0; b < BUCKETS; b++) { count += hist[b]; if (count >= rank) return Math.pow(1.01, b); }
    return 0;
  }
  return {driver: 'orm-direct-v1', start_ns: wallStart * 1e6, end_ns: (wallStart + end - start) * 1e6,
    duration_us: Math.round((end - start) * 1000), operations, errors, mean_us: successes ? sum / successes : 0,
    p50_us: percentile(.5), p90_us: percentile(.9), p95_us: percentile(.95), p99_us: percentile(.99),
    rate_ratio: c.rate > 0 ? operations / (c.rate * c.duration_ms / 1000) : 1, max_lag_us: lag, first_error: first};
}
module.exports = {runDirect, random, operation};
