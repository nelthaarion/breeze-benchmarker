'use strict';
// PLATFORM-OWNED (injected as zz_launcher.js). Starts the contributor's server.js once per usable CPU
// with Node's cluster module, so a Node.js framework uses the whole machine exactly like a Go or Rust
// server does. Without it a Node process is limited to a single core and the benchmark would measure
// "one core of Node" against "all cores of Go". Contributors may not use cluster, worker_threads or
// child_process themselves (see language.yaml); the platform does it once, identically, for everyone.
const cluster = require('node:cluster');
const os = require('node:os');

// Every worker needs memory of its own; do not start more of them than the container's limit can hold.
const PER_WORKER_BYTES = 100 * 1024 * 1024;

function workerCount() {
  const cpus = typeof os.availableParallelism === 'function' ? os.availableParallelism() : os.cpus().length;
  const limit = typeof process.constrainedMemory === 'function' ? process.constrainedMemory() : 0;
  const byMemory = limit > 0 && limit < os.totalmem() ? Math.floor(limit / PER_WORKER_BYTES) : cpus;
  return Math.max(1, Math.min(cpus, byMemory));
}

if (cluster.isPrimary) {
  const n = workerCount();
  for (let i = 0; i < n; i++) cluster.fork();
  // A crashed worker is a failed benchmark: do not hide it by restarting it.
  cluster.on('exit', (worker, code, signal) => {
    console.error(`worker ${worker.process.pid} exited (code=${code}, signal=${signal})`);
    process.exit(1);
  });
} else {
  require('./server.js');
}
