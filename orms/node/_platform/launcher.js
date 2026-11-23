'use strict';
// PLATFORM-OWNED (injected as zz_launcher.js). Starts the shared harness once per usable CPU with Node's
// cluster module so a Node.js ORM can use the whole machine like every other language.
//
// The database connection pool is the one thing that must NOT grow with the number of CPUs: every ORM
// gets DB_POOL_SIZE connections in total. The launcher therefore starts at most that many workers and
// splits the pool between them (for example 10 connections on 4 workers: 3 + 3 + 2 + 2).
const cluster = require('node:cluster');
const os = require('node:os');

const PER_WORKER_BYTES = 100 * 1024 * 1024;
const total = Math.max(1, Number.parseInt(process.env.DB_POOL_SIZE, 10) || 10);

function workerCount() {
  const cpus = typeof os.availableParallelism === 'function' ? os.availableParallelism() : os.cpus().length;
  const limit = typeof process.constrainedMemory === 'function' ? process.constrainedMemory() : 0;
  const byMemory = limit > 0 && limit < os.totalmem() ? Math.floor(limit / PER_WORKER_BYTES) : cpus;
  return Math.max(1, Math.min(cpus, byMemory, total));
}

if (cluster.isPrimary) {
  const n = workerCount();
  const base = Math.floor(total / n);
  const extra = total % n;
  for (let i = 0; i < n; i++) cluster.fork({ DB_POOL_SIZE: String(base + (i < extra ? 1 : 0)) });
  cluster.on('exit', (worker, code, signal) => {
    console.error(`worker ${worker.process.pid} exited (code=${code}, signal=${signal})`);
    process.exit(1);
  });
} else {
  require('./server.js');
}
