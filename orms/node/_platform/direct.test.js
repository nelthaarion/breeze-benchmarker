'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const {runDirect, random} = require('./direct');
function fake() {
 const deleted = new Set();
 return {
  async single(id) { return {id,name:`User ${id}`,email:`user${id}@example.com`,country:['NL','US','DE','FR','GB'][id%5],age:18+id%60}; },
  async multiple(n,off) { return Array.from({length:n},(_,i)=>({id:off+i+1})); },
  async complex() { return Array(20).fill({}); },
  async relations(id) { return {id,posts:Array(10).fill({})}; },
  async insert() { return 10001; }, async bulkInsert(us) { return us.length; }, async update() { return 10; },
  async remove(id) { assert(!deleted.has(id)); deleted.add(id); return 1; }
 };
}
const cmd = {duration_ms:60,concurrency:4,rate:100,rate_end:5000,seed:42,nonce:'test',scratch_rows:1000};
test('Go/Node share uint32 input generation',()=>{const r=random(42,7);assert.deepEqual([r(10000),r(10000),r(10000)],[5221,3230,3788]);});
for (const ep of ['single','multiple','complex','relations','insert','bulk_insert','update','delete']) {
 test(`direct ${ep}`,async()=>{const r=await runDirect(fake(),{...cmd,endpoint:`orm_${ep}`});assert.equal(r.errors,0);assert(r.operations>=5);assert.equal(r.latency_samples,r.operations);assert(r.p50_us>0);assert(r.p50_us<=r.p90_us&&r.p90_us<=r.p95_us&&r.p95_us<=r.p99_us&&r.p99_us<=r.p99_9_us);assert(r.latency_histogram);});
}
test('delete exhaustion is an error, not a zero-row fast-path benchmark',async()=>{const r=await runDirect(fake(),{...cmd,endpoint:'orm_delete',rate:0,rate_end:0,scratch_rows:2});assert(r.errors>0);assert.match(r.first_error,/exhausted/);assert(r.latency_samples<r.operations);});
test('bad results are counted',async()=>{const st=fake();st.single=async()=>({id:0});const r=await runDirect(st,{...cmd,endpoint:'orm_single'});assert(r.errors>0);assert.equal(r.operations,r.errors);assert(r.latency_samples>0);});
test('cancel propagates',async()=>{await assert.rejects(runDirect(fake(),{...cmd,endpoint:'orm_single'},()=>true),/cancelled/);});
