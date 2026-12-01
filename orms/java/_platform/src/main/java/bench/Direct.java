package bench;

import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.atomic.AtomicLong;

/**
 * The direct ORM driver: one control request drives direct Store calls, no per-operation HTTP.
 * Latency is measured from the scheduled send time (coordinated-omission corrected), matching
 * ZRK. The worker model, seed mixing and histogram layout (2048 buckets, 1% geometric growth,
 * base64 little-endian uint64 counts) are byte-compatible with the Go and Node platform drivers,
 * so every ORM receives the same input stream for a given seed and sequence number.
 */
final class Direct {
    static final int BUCKETS = 2048;
    static final double LOG = Math.log(1.01);
    static final String[] COUNTRIES = {"NL", "US", "DE", "FR", "GB"};

    interface Cancelled { boolean get(); }

    static final class Command {
        String endpoint;
        long durationMs, concurrency, rate, rateEnd, seed, scratchRows;
        String nonce;
    }

    interface Op { void run() throws Exception; }

    static final class InvalidCommandException extends RuntimeException {
        InvalidCommandException(String message) { super(message); }
    }

    /** xorshift32 and seed mixing match the Go and Node drivers, including uint32 overflow. */
    static final class Rnd {
        private long x;

        Rnd(long seed, long seq) {
            x = (seed ^ ((seq + 1) * 2654435761L)) & 0xFFFFFFFFL;
            if (x == 0) {
                x = 1;
            }
        }

        long next(long n) {
            x = (x ^ ((x << 13) & 0xFFFFFFFFL)) & 0xFFFFFFFFL;
            x = (x ^ (x >>> 17)) & 0xFFFFFFFFL;
            x = (x ^ ((x << 5) & 0xFFFFFFFFL)) & 0xFFFFFFFFL;
            return x % n;
        }
    }

    static InvalidCommandException validate(Command c) {
        if (c.endpoint == null || c.nonce == null || c.nonce.length() > 100
                || c.durationMs < 1 || c.durationMs > 600000
                || c.concurrency < 1 || c.concurrency > 1024
                || c.rate < 0 || c.rate > 10000000 || c.rateEnd < 0 || c.rateEnd > 10000000
                || (c.rate == 0 && c.rateEnd != 0)) {
            return new InvalidCommandException("invalid direct benchmark settings");
        }
        return null;
    }

    static Op operation(Store st, Command c, long seq, Rnd rnd) {
        final long id = 1 + rnd.next(10000); // drawn for every endpoint, matching Go/Node
        switch (c.endpoint) {
            case "orm_single":
                return () -> {
                    Store.User u = st.single((int) id);
                    if (u == null || u.id != id || !("User " + id).equals(u.name)
                            || !("user" + id + "@example.com").equals(u.email)
                            || !COUNTRIES[(int) (id % 5)].equals(u.country) || u.age != 18 + id % 60) {
                        throw new IllegalStateException("single returned incorrect user");
                    }
                };
            case "orm_multiple": {
                final long off = 1 + rnd.next(9979);
                return () -> {
                    List<Store.User> us = st.multiple(20, (int) off);
                    if (us.size() != 20) {
                        throw new IllegalStateException("multiple returned " + us.size() + " users");
                    }
                    for (int n = 0; n < us.size(); n++) {
                        if (us.get(n).id != off + n + 1) {
                            throw new IllegalStateException("multiple ordering mismatch");
                        }
                    }
                };
            }
            case "orm_complex": {
                final String country = COUNTRIES[(int) rnd.next(5)];
                final int views = 800 + (int) rnd.next(151);
                return () -> {
                    if (st.complex(country, views).size() != 20) {
                        throw new IllegalStateException("complex shape mismatch");
                    }
                };
            }
            case "orm_relations":
                return () -> {
                    Store.UserWithPosts u = st.relations((int) id);
                    if (u == null || u.user.id != id || u.posts.size() != 10) {
                        throw new IllegalStateException("relations shape mismatch");
                    }
                };
            case "orm_insert":
            case "orm_bulk_insert": {
                final int n = "orm_bulk_insert".equals(c.endpoint) ? 10 : 1;
                List<Store.NewUser> us = new ArrayList<>(n);
                for (int j = 0; j < n; j++) {
                    us.add(new Store.NewUser("bench-" + seq,
                            c.nonce + "-" + seq + "-" + j + "@example.com",
                            COUNTRIES[(int) rnd.next(5)], 18 + (int) rnd.next(60)));
                }
                if (n == 1) {
                    return () -> {
                        if (st.insert(us.get(0)) <= 10000) {
                            throw new IllegalStateException("insert did not return a new id");
                        }
                    };
                }
                return () -> {
                    if (st.bulkInsert(us) != 10) {
                        throw new IllegalStateException("bulk insert affected wrong row count");
                    }
                };
            }
            case "orm_update":
                return () -> {
                    if (st.update((int) id) != 10) {
                        throw new IllegalStateException("update affected wrong row count");
                    }
                };
            case "orm_delete":
                if (seq >= c.scratchRows) {
                    throw new IllegalStateException("scratch rows exhausted; refusing to reuse deleted ids");
                }
                return () -> {
                    if (st.delete((int) seq + 1) != 1) {
                        throw new IllegalStateException("delete affected wrong row count");
                    }
                };
            default:
                throw new InvalidCommandException("unknown direct endpoint " + c.endpoint);
        }
    }

    /** Milliseconds after start when operation #seq is due; mirrors the Go/Node drivers. */
    static double scheduledOffset(long seq, double durationMs, double rateStart, double rateEnd) {
        if (rateStart <= 0 || seq <= 0) {
            return 0;
        }
        if (rateEnd <= 0) {
            rateEnd = rateStart;
        }
        double seconds = durationMs / 1000.0;
        double delta = rateEnd - rateStart;
        if (Math.abs(delta) < 1e-9) {
            return seq / rateStart * 1000;
        }
        double disc = rateStart * rateStart + 2 * delta * seq / seconds;
        if (disc <= 0) {
            return durationMs;
        }
        return 2 * seq / (rateStart + Math.sqrt(disc)) * 1000;
    }

    static final class Counts {
        final long[] hist = new long[BUCKETS];
        long ops, errors, samples;
        double sum, lag;
        String first = "";
    }

    static java.util.Map<String, Object> run(Store st, Command c, Cancelled cancelled) {
        InvalidCommandException bad = validate(c);
        if (bad != null) {
            throw bad;
        }
        operation(st, c, 0, new Rnd(c.seed, 0)); // surface unknown endpoints before the clock starts

        AtomicLong ticket = new AtomicLong();
        Counts[] workers = new Counts[(int) c.concurrency];
        for (int i = 0; i < workers.length; i++) {
            workers[i] = new Counts();
        }
        long startNano = System.nanoTime();
        long startNs = System.currentTimeMillis() * 1_000_000L;
        double deadlineMs = c.durationMs;

        Thread[] threads = new Thread[workers.length];
        for (int w = 0; w < workers.length; w++) {
            final Counts h = workers[w];
            threads[w] = new Thread(() -> {
                try {
                    while (!cancelled.get() && elapsedMs(startNano) < deadlineMs) {
                        long seq = ticket.getAndIncrement();
                        // Prepare inputs before the scheduled send, matching ZRK's Lua request() hook.
                        Op op;
                        try {
                            op = operation(st, c, seq, new Rnd(c.seed, seq));
                        } catch (Exception e) {
                            h.ops++;
                            h.errors++;
                            if (h.first.isEmpty()) {
                                h.first = String.valueOf(e);
                            }
                            return;
                        }
                        double dueMs = c.rate > 0
                                ? scheduledOffset(seq, c.durationMs, c.rate, c.rateEnd > 0 ? c.rateEnd : c.rate)
                                : elapsedMs(startNano);
                        if (dueMs >= deadlineMs) {
                            return;
                        }
                        while (elapsedMs(startNano) < dueMs && !cancelled.get()) {
                            sleep(Math.min(dueMs - elapsedMs(startNano), 25));
                        }
                        if (cancelled.get() || elapsedMs(startNano) >= deadlineMs) {
                            return;
                        }
                        double opStartMs = elapsedMs(startNano);
                        double originMs = c.rate > 0 ? dueMs : opStartMs;
                        h.lag = Math.max(h.lag, (opStartMs - originMs) * 1000);
                        h.ops++;
                        double us;
                        try {
                            op.run();
                            us = (elapsedMs(startNano) - originMs) * 1000;
                        } catch (Exception e) {
                            us = (elapsedMs(startNano) - originMs) * 1000;
                            h.errors++;
                            if (h.first.isEmpty()) {
                                h.first = String.valueOf(e);
                            }
                        }
                        record(h, us);
                    }
                } catch (InterruptedException ie) {
                    Thread.currentThread().interrupt();
                }
            }, "orm-direct-" + w);
            threads[w].start();
        }
        for (Thread t : threads) {
            try {
                t.join();
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                throw new InvalidCommandException("direct run interrupted");
            }
        }
        long endNano = System.nanoTime();
        if (cancelled.get()) {
            throw new InvalidCommandException("direct run cancelled");
        }

        Counts total = new Counts();
        for (Counts h : workers) {
            total.ops += h.ops;
            total.errors += h.errors;
            total.samples += h.samples;
            total.sum += h.sum;
            total.lag = Math.max(total.lag, h.lag);
            if (total.first.isEmpty()) {
                total.first = h.first;
            }
            for (int b = 0; b < BUCKETS; b++) {
                total.hist[b] += h.hist[b];
            }
        }

        java.util.Map<String, Object> out = new java.util.LinkedHashMap<>();
        out.put("driver", "orm-direct-v3");
        out.put("start_ns", startNs);
        out.put("end_ns", startNs + (endNano - startNano));
        out.put("duration_us", Math.round((endNano - startNano) / 1000.0));
        out.put("operations", total.ops);
        out.put("errors", total.errors);
        out.put("latency_samples", total.samples);
        out.put("mean_us", total.samples > 0 ? total.sum / total.samples : 0);
        out.put("p50_us", percentile(total, 0.5));
        out.put("p90_us", percentile(total, 0.9));
        out.put("p95_us", percentile(total, 0.95));
        out.put("p99_us", percentile(total, 0.99));
        out.put("p99_9_us", percentile(total, 0.999));
        double endRate = c.rateEnd > 0 ? c.rateEnd : c.rate;
        out.put("rate_ratio", c.rate > 0
                ? total.ops / ((c.rate + endRate) / 2 * c.durationMs / 1000) : 1.0);
        out.put("max_lag_us", total.lag);
        out.put("first_error", total.first);
        java.nio.ByteBuffer buf = java.nio.ByteBuffer.allocate(BUCKETS * 8)
                .order(java.nio.ByteOrder.LITTLE_ENDIAN);
        for (int b = 0; b < BUCKETS; b++) {
            buf.putLong(total.hist[b]);
        }
        out.put("latency_histogram", java.util.Base64.getEncoder().encodeToString(buf.array()));
        out.put("latency_histogram_format", "orm-geometric-1pct-v1");
        return out;
    }

    private static double elapsedMs(long startNano) {
        return (System.nanoTime() - startNano) / 1e6;
    }

    private static void record(Counts h, double us) {
        int b = 0;
        if (us > 1) {
            b = (int) Math.ceil(Math.log(us) / LOG);
        }
        if (b >= BUCKETS) {
            b = BUCKETS - 1;
        }
        h.hist[b]++;
        h.samples++;
        h.sum += us;
    }

    static double percentile(Counts total, double p) {
        if (total.samples <= 0) {
            return 0;
        }
        long rank = (long) Math.ceil(p * total.samples);
        long count = 0;
        for (int b = 0; b < BUCKETS; b++) {
            count += total.hist[b];
            if (count >= rank) {
                return Math.pow(1.01, b);
            }
        }
        return 0;
    }

    private static void sleep(double ms) throws InterruptedException {
        if (ms <= 0.2) {
            return;
        }
        Thread.sleep((long) ms, (int) ((ms % 1) * 1_000_000));
    }
}
