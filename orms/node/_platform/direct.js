'use strict';
// One control request drives direct Store calls; no per-operation HTTP or JSON body parsing.
// Latency is measured from the scheduled send time (coordinated-omission corrected), matching ZRK.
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
function scheduledOffset(seq, durationMs, rateStart, rateEnd) {
  if (rateStart <= 0 || seq <= 0) return 0;
  if (!rateEnd) rateEnd = rateStart;
  const seconds = durationMs / 1000, delta = rateEnd - rateStart;
  if (Math.abs(delta) < 1e-9) return seq / rateStart * 1000;
  const disc = rateStart * rateStart + 2 * delta * seq / seconds;
  if (disc <= 0) return durationMs;
  return (2 * seq / (rateStart + Math.sqrt(disc))) * 1000;
}
async function runDirect(store, c, cancelled = () => false) {
  c.rate_end ??= 0;
  for (const key of ['duration_ms', 'concurrency', 'rate', 'seed', 'scratch_rows']) if (!Number.isInteger(c[key])) throw Error(`invalid ${key}`);
  if (c.duration_ms < 1 || c.duration_ms > 600000 || c.concurrency < 1 || c.concurrency > 1024 || c.rate < 0 || c.rate > 10000000 || !Number.isInteger(c.rate_end) || c.rate_end < 0 || c.rate_end > 10000000 || (c.rate === 0 && c.rate_end !== 0) || typeof c.nonce !== 'string' || c.nonce.length > 100) throw Error('invalid direct benchmark settings');
  operation(store, c, 0);
  const hist = new Float64Array(BUCKETS);
  let ticket = 0, operations = 0, errors = 0, samples = 0, sum = 0, lag = 0, first = '';
  const wallStart = Date.now(), start = performance.now(), deadline = start + c.duration_ms;
  async function worker() {
    // The periodic yield also bounds overhead of immediately-resolving stores and fake tests.
    let loops = 0;
    while (!cancelled() && performance.now() < deadline) {
      const seq = ticket++;
      // Prepare inputs before the scheduled send, matching ZRK's Lua request() hook.
      let op;
      try { op = operation(store, c, seq); }
      catch (e) { operations++; errors++; first ||= String(e.message || e); return; }
      const due = c.rate > 0 ? start + scheduledOffset(seq, c.duration_ms, c.rate, c.rate_end || c.rate) : performance.now();
      if (due >= deadline) return;
      while (performance.now() < due && !cancelled()) await sleep(Math.min(due - performance.now(), 25));
      if (cancelled() || performance.now() >= deadline) return;
      const opStart = performance.now(), origin = c.rate > 0 ? due : opStart;
      lag = Math.max(lag, (opStart - origin) * 1000);
      try {
        await op();
      } catch (e) { errors++; first ||= String(e.message || e); }
      const us = (performance.now() - origin) * 1000;
      const bucket = Math.min(BUCKETS - 1, Math.max(0, Math.ceil(Math.log(Math.max(1, us)) / LOG)));
      hist[bucket]++; samples++; sum += us;
      operations++;
      if (++loops % 256 === 0) await new Promise(resolve => setImmediate(resolve));
    }
  }
  await Promise.all(Array.from({length: c.concurrency}, worker));
  const end = performance.now();
  if (cancelled()) throw Error('direct run cancelled');
  function percentile(p) {
    if (!samples) return 0;
    // Same quantile definition as HdrHistogram (rank = round(p*n), at least 1), so pooled ORM
    // percentiles mean the same thing as the framework suite's HDR percentiles.
    const rank = Math.max(1, Math.round(p * samples)); let count = 0;
    for (let b = 0; b < BUCKETS; b++) { count += hist[b]; if (count >= rank) return Math.pow(1.01, b); }
    return 0;
  }
  const histBytes = Buffer.alloc(BUCKETS * 8);
  for (let b = 0; b < BUCKETS; b++) histBytes.writeBigUInt64LE(BigInt(hist[b]), b * 8);
  const endRate = c.rate_end || c.rate;
  const averageRate = (c.rate + endRate) / 2;
  return {driver: 'orm-direct-v3', start_ns: wallStart * 1e6, end_ns: (wallStart + end - start) * 1e6,
    duration_us: Math.round((end - start) * 1000), operations, errors, latency_samples: samples, mean_us: samples ? sum / samples : 0,
    p50_us: percentile(.5), p90_us: percentile(.9), p95_us: percentile(.95), p99_us: percentile(.99), p99_9_us: percentile(.999),
    rate_ratio: c.rate > 0 ? operations / (averageRate * c.duration_ms / 1000) : 1, max_lag_us: lag, first_error: first,
    latency_histogram: histBytes.toString('base64'), latency_histogram_format: 'orm-geometric-1pct-v1'};
}
module.exports = {runDirect, random, operation, scheduledOffset};
