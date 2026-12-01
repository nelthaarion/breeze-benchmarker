// PLATFORM-OWNED. The direct ORM driver: one control request drives direct Store calls, no
// per-operation HTTP. Latency is measured from the scheduled send time (coordinated-omission
// corrected), matching ZRK. The worker model, seed mixing and histogram layout (2048 buckets,
// 1% geometric growth, base64 little-endian uint64 counts) are byte-compatible with the Go, Node
// and Python platform drivers, so every ORM receives the same input stream for a seed + sequence.
using System.Buffers.Binary;
using System.Diagnostics;
using System.Text.Json.Serialization;

#pragma warning disable CS1591

public sealed class DirectCommand
{
    [JsonPropertyName("endpoint")] public string? Endpoint { get; set; }
    [JsonPropertyName("duration_ms")] public long DurationMs { get; set; }
    [JsonPropertyName("concurrency")] public long Concurrency { get; set; }
    [JsonPropertyName("rate")] public long Rate { get; set; }
    [JsonPropertyName("rate_end")] public long RateEnd { get; set; }
    [JsonPropertyName("seed")] public uint Seed { get; set; }
    [JsonPropertyName("nonce")] public string? Nonce { get; set; }
    [JsonPropertyName("scratch_rows")] public long ScratchRows { get; set; }
}

public sealed class DirectSummary
{
    [JsonPropertyName("driver")] public string Driver { get; set; } = "orm-direct-v3";
    [JsonPropertyName("start_ns")] public long StartNs { get; set; }
    [JsonPropertyName("end_ns")] public long EndNs { get; set; }
    [JsonPropertyName("duration_us")] public long DurationUs { get; set; }
    [JsonPropertyName("operations")] public long Operations { get; set; }
    [JsonPropertyName("errors")] public long Errors { get; set; }
    [JsonPropertyName("mean_us")] public double MeanUs { get; set; }
    [JsonPropertyName("p50_us")] public double P50Us { get; set; }
    [JsonPropertyName("p90_us")] public double P90Us { get; set; }
    [JsonPropertyName("p95_us")] public double P95Us { get; set; }
    [JsonPropertyName("p99_us")] public double P99Us { get; set; }
    [JsonPropertyName("p99_9_us")] public double P999Us { get; set; }
    [JsonPropertyName("latency_samples")] public long LatencySamples { get; set; }
    [JsonPropertyName("latency_histogram")] public string LatencyHistogram { get; set; } = "";
    [JsonPropertyName("latency_histogram_format")] public string LatencyHistogramFormat { get; set; } = "orm-geometric-1pct-v1";
    [JsonPropertyName("rate_ratio")] public double RateRatio { get; set; }
    [JsonPropertyName("max_lag_us")] public double MaxLagUs { get; set; }
    [JsonPropertyName("first_error")] public string FirstError { get; set; } = "";
}

public sealed class InvalidCommandException : Exception
{
    public InvalidCommandException(string message) : base(message) { }
}

public static class Direct
{
    private const int Buckets = 2048;
    private static readonly double LogBucket = Math.Log(1.01);

    private static readonly string[] Countries = { "NL", "US", "DE", "FR", "GB" };

    /// xorshift32 and seed mixing match the Go, Node and Python drivers.
    private sealed class Rnd
    {
        private uint _x;

        public Rnd(uint seed, uint seq)
        {
            _x = seed ^ (seq + 1) * 2654435761u;
            if (_x == 0) { _x = 1; }
        }

        public uint Next(uint n)
        {
            _x ^= _x << 13;
            _x ^= _x >> 17;
            _x ^= _x << 5;
            return _x % n;
        }
    }

    private sealed class Counts
    {
        public readonly long[] Hist = new long[Buckets];
        public long Ops, Errors, Samples;
        public double Sum, Lag;
        public string First = "";
    }

    public delegate bool Cancelled();

    public static DirectSummary Run(IStore store, DirectCommand c, CancellationToken cancel)
    {
        Validate(c);
        Operation(store, c, 0, new Rnd(c.Seed, 0)); // surface unknown endpoints before the clock starts

        long ticket = 0;
        var workers = new Counts[(int)c.Concurrency];
        for (int i = 0; i < workers.Length; i++) { workers[i] = new Counts(); }
        var startWatch = Stopwatch.StartNew();
        long startNs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds() * 1_000_000L;
        double deadlineMs = c.DurationMs;

        var threads = new Thread[workers.Length];
        for (int w = 0; w < workers.Length; w++)
        {
            var h = workers[w];
            threads[w] = new Thread(() =>
            {
                while (!cancel.IsCancellationRequested && Elapsed() < deadlineMs)
                {
                    long seq = Interlocked.Increment(ref ticket) - 1;
                    // Prepare inputs before the scheduled send, matching ZRK's Lua request() hook.
                    Action op;
                    try
                    {
                        op = Operation(store, c, seq, new Rnd(c.Seed, (uint)seq));
                    }
                    catch (Exception e)
                    {
                        h.Ops++; h.Errors++;
                        if (h.First.Length == 0) { h.First = e.Message; }
                        return;
                    }
                    double dueMs = c.Rate > 0
                        ? ScheduledOffset(seq, c.DurationMs, c.Rate, c.RateEnd > 0 ? c.RateEnd : c.Rate)
                        : Elapsed();
                    if (dueMs >= deadlineMs) { return; }
                    while (Elapsed() < dueMs && !cancel.IsCancellationRequested)
                    {
                        if (dueMs - Elapsed() > 0.2)
                        {
                            Thread.Sleep((int)Math.Clamp(dueMs - Elapsed(), 0, 25));
                        }
                    }
                    if (cancel.IsCancellationRequested || Elapsed() >= deadlineMs) { return; }
                    double opStartMs = Elapsed();
                    double originMs = c.Rate > 0 ? dueMs : opStartMs;
                    h.Lag = Math.Max(h.Lag, (opStartMs - originMs) * 1000);
                    h.Ops++;
                    double us;
                    try
                    {
                        op();
                        us = (Elapsed() - originMs) * 1000;
                    }
                    catch (Exception e)
                    {
                        us = (Elapsed() - originMs) * 1000;
                        h.Errors++;
                        if (h.First.Length == 0) { h.First = e.Message; }
                    }
                    Record(h, us);
                }
            })
            { IsBackground = true, Name = "orm-direct-" + w };
            threads[w].Start();
        }
        foreach (var t in threads) { t.Join(); }
        double totalMs = Elapsed();
        long elapsedNs = (long)(totalMs * 1_000_000.0);
        cancel.ThrowIfCancellationRequested();

        var total = new Counts();
        foreach (var h in workers)
        {
            total.Ops += h.Ops; total.Errors += h.Errors; total.Samples += h.Samples;
            total.Sum += h.Sum; total.Lag = Math.Max(total.Lag, h.Lag);
            if (total.First.Length == 0) { total.First = h.First; }
            for (int b = 0; b < Buckets; b++) { total.Hist[b] += h.Hist[b]; }
        }

        byte[] histBytes = new byte[Buckets * 8];
        for (int b = 0; b < Buckets; b++)
        {
            BinaryPrimitives.WriteInt64LittleEndian(histBytes.AsSpan(b * 8, 8), total.Hist[b]);
        }
        long endRate = c.RateEnd > 0 ? c.RateEnd : c.Rate;
        return new DirectSummary
        {
            StartNs = startNs,
            EndNs = startNs + elapsedNs,
            DurationUs = (long)Math.Round(totalMs * 1000),
            Operations = total.Ops,
            Errors = total.Errors,
            LatencySamples = total.Samples,
            MeanUs = total.Samples > 0 ? total.Sum / total.Samples : 0,
            P50Us = Percentile(total, 0.5),
            P90Us = Percentile(total, 0.9),
            P95Us = Percentile(total, 0.95),
            P99Us = Percentile(total, 0.99),
            P999Us = Percentile(total, 0.999),
            RateRatio = c.Rate > 0 ? total.Ops / ((c.Rate + endRate) / 2.0 * c.DurationMs / 1000) : 1.0,
            MaxLagUs = total.Lag,
            FirstError = total.First,
            LatencyHistogram = Convert.ToBase64String(histBytes),
        };

        double Elapsed() => startWatch.Elapsed.TotalMilliseconds;
    }

    private static void Validate(DirectCommand c)
    {
        if (c.Endpoint is null || c.Nonce is null || c.Nonce.Length > 100
            || c.DurationMs < 1 || c.DurationMs > 600000
            || c.Concurrency < 1 || c.Concurrency > 1024
            || c.Rate < 0 || c.Rate > 10000000 || c.RateEnd < 0 || c.RateEnd > 10000000
            || (c.Rate == 0 && c.RateEnd != 0))
        {
            throw new InvalidCommandException("invalid direct benchmark settings");
        }
    }

    private static Action Operation(IStore store, DirectCommand c, long seq, Rnd rnd)
    {
        long id = 1 + rnd.Next(10000); // drawn for every endpoint, matching the other drivers
        switch (c.Endpoint)
        {
            case "orm_single":
                return () =>
                {
                    var u = store.Single((int)id);
                    if (u is null || u.id != id || u.name != "User " + id || u.email != "user" + id + "@example.com"
                        || u.country != Countries[id % 5] || u.age != 18 + id % 60)
                    {
                        throw new InvalidOperationException("single returned incorrect user");
                    }
                };
            case "orm_multiple":
                long off = 1 + rnd.Next(9979);
                return () =>
                {
                    var us = store.Multiple(20, (int)off);
                    if (us.Count != 20)
                    {
                        throw new InvalidOperationException("multiple ordering/shape mismatch");
                    }
                    for (int n = 0; n < us.Count; n++)
                    {
                        if (us[n].id != off + n + 1)
                        {
                            throw new InvalidOperationException("multiple ordering/shape mismatch");
                        }
                    }
                };
            case "orm_complex":
                string country = Countries[rnd.Next(5)];
                int views = 800 + (int)rnd.Next(151);
                return () =>
                {
                    if (store.Complex(country, views).Count != 20)
                    {
                        throw new InvalidOperationException("complex shape mismatch");
                    }
                };
            case "orm_relations":
                return () =>
                {
                    var u = store.Relations((int)id);
                    if (u is null || u.id != id || u.posts.Count != 10)
                    {
                        throw new InvalidOperationException("relations shape mismatch");
                    }
                };
            case "orm_insert":
            case "orm_bulk_insert":
                int n = c.Endpoint == "orm_bulk_insert" ? 10 : 1;
                var users = new List<NewUser>(n);
                for (int j = 0; j < n; j++)
                {
                    users.Add(new NewUser("bench-" + seq,
                        c.Nonce + "-" + seq + "-" + j + "@example.com",
                        Countries[rnd.Next(5)], 18 + (int)rnd.Next(60)));
                }
                if (n == 1)
                {
                    return () =>
                    {
                        if (store.Insert(users[0]) <= 10000)
                        {
                            throw new InvalidOperationException("insert did not return a new id");
                        }
                    };
                }
                return () =>
                {
                    if (store.BulkInsert(users) != 10)
                    {
                        throw new InvalidOperationException("bulk insert affected wrong row count");
                    }
                };
            case "orm_update":
                return () =>
                {
                    if (store.Update((int)id) != 10)
                    {
                        throw new InvalidOperationException("update affected wrong row count");
                    }
                };
            case "orm_delete":
                if (seq >= c.ScratchRows)
                {
                    throw new InvalidOperationException("scratch rows exhausted; refusing to reuse deleted ids");
                }
                return () =>
                {
                    if (store.Delete((int)seq + 1) != 1)
                    {
                        throw new InvalidOperationException("delete affected wrong row count");
                    }
                };
            default:
                throw new InvalidCommandException("unknown direct endpoint " + c.Endpoint);
        }
    }

    /// Milliseconds after start when operation #seq is due; mirrors the Go/Node/Python drivers.
    private static double ScheduledOffset(long seq, double durationMs, double rateStart, double rateEnd)
    {
        if (rateStart <= 0 || seq <= 0) { return 0; }
        if (rateEnd <= 0) { rateEnd = rateStart; }
        double seconds = durationMs / 1000.0;
        double delta = rateEnd - rateStart;
        if (Math.Abs(delta) < 1e-9) { return seq / rateStart * 1000; }
        double disc = rateStart * rateStart + 2 * delta * seq / seconds;
        if (disc <= 0) { return durationMs; }
        return 2 * seq / (rateStart + Math.Sqrt(disc)) * 1000;
    }

    private static void Record(Counts h, double us)
    {
        int b = 0;
        if (us > 1) { b = (int)Math.Ceiling(Math.Log(us) / LogBucket); }
        if (b >= Buckets) { b = Buckets - 1; }
        h.Hist[b]++;
        h.Samples++;
        h.Sum += us;
    }

    private static double Percentile(Counts total, double p)
    {
        if (total.Samples <= 0) { return 0; }
        long rank = (long)Math.Ceiling(p * total.Samples);
        long count = 0;
        for (int b = 0; b < Buckets; b++)
        {
            count += total.Hist[b];
            if (count >= rank) { return Math.Pow(1.01, b); }
        }
        return 0;
    }
}
