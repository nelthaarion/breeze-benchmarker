// PLATFORM-OWNED (injected as zz_launcher.ts). Starts the contributor's server.ts once per usable CPU.
// Every worker binds the same port with reusePort (SO_REUSEPORT), so the kernel spreads connections between
// them and Bun uses the whole machine like a Go or Rust server does. Contributors may not spawn processes or
// workers themselves (see language.yaml); the platform does it once, identically, for everyone.
import { availableParallelism } from 'node:os';

const PER_WORKER_BYTES = 100 * 1024 * 1024;
const cpus = availableParallelism();
const limit = Number(await Bun.file('/sys/fs/cgroup/memory.max').text().catch(() => 'max'));
const byMemory = Number.isFinite(limit) && limit > 0 ? Math.floor(limit / PER_WORKER_BYTES) : cpus;
const n = Math.max(1, Math.min(cpus, byMemory));

if (process.env.BENCH_WORKER === '1') {
  await import('./server.ts');
} else {
  for (let i = 0; i < n; i++) {
    const child = Bun.spawn([process.execPath, import.meta.path], {
      env: { ...process.env, BENCH_WORKER: '1' },
      stdout: 'inherit',
      stderr: 'inherit',
    });
    // A crashed worker is a failed benchmark: do not hide it by restarting it.
    child.exited.then((code) => {
      console.error(`worker ${child.pid} exited (code=${code})`);
      process.exit(1);
    });
  }
}
