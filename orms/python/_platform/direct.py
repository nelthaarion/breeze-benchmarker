"""One control request drives direct Store calls; no per-operation HTTP or JSON body parsing.

Latency is measured from the scheduled send time (coordinated-omission corrected), matching ZRK.
The worker model mirrors the Go/Node drivers of the platform: N worker threads pull sequence
numbers from one counter, prepare the operation before its scheduled send, and record the
latency into a 2048-bucket geometric histogram (1% bucket error) that is exported base64,
little-endian uint64 counts.
"""
import base64
import itertools
import math
import struct
import threading
import time

LOG = math.log(1.01)
BUCKETS = 2048
COUNTRIES = ["NL", "US", "DE", "FR", "GB"]


class InvalidCommand(Exception):
    pass


def _random(seed, seq):
    """xorshift32 with the same seed mixing as the Go/Node drivers (uint32 arithmetic)."""
    x = (seed ^ ((seq + 1) * 2654435761)) & 0xFFFFFFFF
    if x == 0:
        x = 1

    def rnd(n):
        nonlocal x
        x ^= (x << 13) & 0xFFFFFFFF
        x ^= x >> 17
        x ^= (x << 5) & 0xFFFFFFFF
        return x % n

    return rnd


def operation(store, c, seq):
    rnd = _random(c["seed"], seq)
    endpoint = c["endpoint"]
    id_ = 1 + rnd(10000)
    if endpoint == "orm_single":
        def op():
            user = store.single(id_)
            if not user or user.get("id") != id_ or user.get("name") != "User %d" % id_ \
                    or user.get("email") != "user%d@example.com" % id_ \
                    or user.get("country") != COUNTRIES[id_ % 5] or user.get("age") != 18 + id_ % 60:
                raise ValueError("single returned incorrect user")
        return op
    if endpoint == "orm_multiple":
        off = 1 + rnd(9979)

        def op():
            users = store.multiple(20, off)
            if len(users) != 20 or any(u.get("id") != off + n + 1 for n, u in enumerate(users)):
                raise ValueError("multiple ordering/shape mismatch")
        return op
    if endpoint == "orm_complex":
        country = COUNTRIES[rnd(5)]
        views = 800 + rnd(151)

        def op():
            if len(store.complex(country, views)) != 20:
                raise ValueError("complex shape mismatch")
        return op
    if endpoint == "orm_relations":
        def op():
            user = store.relations(id_)
            if not user or user.get("id") != id_ or len(user.get("posts", [])) != 10:
                raise ValueError("relations shape mismatch")
        return op
    if endpoint in ("orm_insert", "orm_bulk_insert"):
        count = 10 if endpoint == "orm_bulk_insert" else 1
        users = [{"name": "bench-%d" % seq,
                  "email": "%s-%d-%d@example.com" % (c["nonce"], seq, j),
                  "country": COUNTRIES[rnd(5)], "age": 18 + rnd(60)} for j in range(count)]
        if count == 1:
            def op():
                if store.insert(users[0]) <= 10000:
                    raise ValueError("insert did not return a new id")
            return op

        def op():
            if store.bulk_insert(users) != 10:
                raise ValueError("bulk insert affected wrong row count")
        return op
    if endpoint == "orm_update":
        def op():
            if store.update(id_) != 10:
                raise ValueError("update affected wrong row count")
        return op
    if endpoint == "orm_delete":
        if seq >= c["scratch_rows"]:
            raise ValueError("scratch rows exhausted; refusing to reuse deleted ids")

        def op():
            if store.remove(seq + 1) != 1:
                raise ValueError("delete affected wrong row count")
        return op
    raise InvalidCommand("unknown direct endpoint %r" % endpoint)


def _scheduled_offset(seq, duration_ms, rate_start, rate_end):
    """Seconds after start when operation #seq is due; mirrors the Go/Node drivers."""
    if rate_start <= 0 or seq <= 0:
        return 0.0
    if rate_end <= 0:
        rate_end = rate_start
    seconds = duration_ms / 1000.0
    delta = rate_end - rate_start
    if abs(delta) < 1e-9:
        return seq / rate_start
    disc = rate_start * rate_start + 2 * delta * seq / seconds
    if disc <= 0:
        return duration_ms / 1000.0
    return 2 * seq / (rate_start + math.sqrt(disc))


def _validate(c):
    for key in ("duration_ms", "concurrency", "rate", "seed", "scratch_rows"):
        value = c.get(key)
        if not isinstance(value, int) or isinstance(value, bool):
            raise InvalidCommand("invalid %s" % key)
    c["rate_end"] = c.get("rate_end", 0)
    if not isinstance(c["rate_end"], int) or isinstance(c["rate_end"], bool):
        raise InvalidCommand("invalid rate_end")
    if c["duration_ms"] < 1 or c["duration_ms"] > 600000 or c["concurrency"] < 1 or c["concurrency"] > 1024 \
            or c["rate"] < 0 or c["rate"] > 10000000 or c["rate_end"] < 0 or c["rate_end"] > 10000000 \
            or (c["rate"] == 0 and c["rate_end"] != 0) \
            or not isinstance(c.get("nonce"), str) or len(c.get("nonce", "")) > 100:
        raise InvalidCommand("invalid direct benchmark settings")
    if not isinstance(c.get("endpoint"), str):
        raise InvalidCommand("invalid endpoint")


def run_direct(store, command, cancelled=lambda: False):
    _validate(command)
    operation(store, command, 0)  # surface unknown endpoints before the clock starts

    c = command
    ticket = itertools.count()  # thread-safe sequence source
    workers = []

    class _Worker:
        def __init__(self):
            self.hist = [0] * BUCKETS
            self.ops = 0
            self.errors = 0
            self.samples = 0
            self.total_us = 0.0
            self.lag_us = 0.0
            self.first = ""

    start_perf = time.perf_counter()
    start_ns = time.time_ns()
    deadline = start_perf + c["duration_ms"] / 1000.0

    def work(w):
        loops = 0
        while not cancelled() and time.perf_counter() < deadline:
            seq = next(ticket)
            # Prepare inputs before the scheduled send, matching ZRK's Lua request() hook.
            try:
                op = operation(store, c, seq)
            except Exception as err:  # construction failure: one failed operation
                w.ops += 1
                w.errors += 1
                w.first = w.first or str(err)
                return
            due = start_perf + _scheduled_offset(seq, c["duration_ms"], c["rate"], c["rate_end"] or c["rate"]) \
                if c["rate"] > 0 else time.perf_counter()
            if due >= deadline:
                return
            while time.perf_counter() < due and not cancelled():
                time.sleep(min(due - time.perf_counter(), 0.025))
            if cancelled() or time.perf_counter() >= deadline:
                return
            op_start = time.perf_counter()
            origin = due if c["rate"] > 0 else op_start
            w.lag_us = max(w.lag_us, (op_start - origin) * 1e6)
            try:
                op()
            except Exception as err:
                w.errors += 1
                w.first = w.first or str(err)
            us = (time.perf_counter() - origin) * 1e6
            bucket = min(BUCKETS - 1, max(0, math.ceil(math.log(max(1.0, us)) / LOG)))
            w.hist[bucket] += 1
            w.samples += 1
            w.total_us += us
            w.ops += 1
            loops += 1
            if loops % 256 == 0:
                time.sleep(0)  # periodic yield, like the Node driver

    threads = []
    for _ in range(c["concurrency"]):
        w = _Worker()
        workers.append(w)
        t = threading.Thread(target=work, args=(w,), daemon=True)
        t.start()
        threads.append(t)
    for t in threads:
        t.join()
    end_perf = time.perf_counter()
    end_ns = time.time_ns()
    if cancelled():
        raise InvalidCommand("direct run cancelled")

    hist = [0] * BUCKETS
    ops = errors = samples = 0
    total_us = 0.0
    lag_us = 0.0
    first = ""
    for w in workers:
        hist = [a + b for a, b in zip(hist, w.hist)]
        ops += w.ops
        errors += w.errors
        samples += w.samples
        total_us += w.total_us
        lag_us = max(lag_us, w.lag_us)
        first = first or w.first

    def percentile(p):
        if not samples:
            return 0.0
        rank = math.ceil(p * samples)
        count = 0
        for b in range(BUCKETS):
            count += hist[b]
            if count >= rank:
                return 1.01 ** b
        return 0.0

    end_rate = c["rate_end"] or c["rate"]
    average_rate = (c["rate"] + end_rate) / 2
    return {
        "driver": "orm-direct-v3",
        "start_ns": start_ns,
        "end_ns": end_ns,
        "duration_us": round((end_perf - start_perf) * 1e6),
        "operations": ops,
        "errors": errors,
        "latency_samples": samples,
        "mean_us": total_us / samples if samples else 0,
        "p50_us": percentile(0.5), "p90_us": percentile(0.9), "p95_us": percentile(0.95),
        "p99_us": percentile(0.99), "p99_9_us": percentile(0.999),
        "rate_ratio": ops / (average_rate * c["duration_ms"] / 1000) if c["rate"] > 0 else 1.0,
        "max_lag_us": lag_us,
        "first_error": first,
        "latency_histogram": base64.b64encode(struct.pack("<2048Q", *hist)).decode(),
        "latency_histogram_format": "orm-geometric-1pct-v1",
    }
