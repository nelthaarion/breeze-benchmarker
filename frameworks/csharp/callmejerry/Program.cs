using System.Collections.Concurrent;
using System.Text;
using System.Text.Json;
using CallMeJerry;

var app = new JerryServer();

// --- cached routes ---

// The complete plaintext payload, prepared before the server starts (a
// constant); the /cached-plaintext handler only replays it.
const string CachedPlaintext = "Hello, World!";

// A bounded, thread-safe cache of complete serialized JSON responses (the
// server may dispatch handlers on several threads). The key covers every input
// the response depends on: the exact name and the parsed age, the same two
// parameters /query reads. One arbitrary entry is evicted when the capacity is
// reached, which bounds memory; the benchmark's ~256-key working set never
// reaches it.
const int QueryCacheCap = 8192;
var queryCache = new ConcurrentDictionary<(string Name, long Age), string>();

// The /cached-query response body: the cached serialized JSON for (name, age),
// built on a miss exactly like /query builds it.
string CachedQuery(string? rawName, string? rawAge)
{
    long.TryParse(rawAge, out var age);
    var name = rawName ?? "";
    if (queryCache.TryGetValue((name, age), out var hit))
    {
        return hit;
    }
    var body = JsonSerializer.Serialize(new { name, age });
    if (queryCache.Count >= QueryCacheCap)
    {
        // bound the cache: drop one arbitrary entry
        foreach (var k in queryCache.Keys)
        {
            queryCache.TryRemove(k, out _);
            break;
        }
    }
    queryCache[(name, age)] = body;
    return body;
}

app.Get("/plaintext", static ctx =>
{
    ctx.SetContentType("text/plain; charset=utf-8"u8);
    ctx.Write("Hello, World!");
});

app.Get("/json", static ctx =>
{
    ctx.SetContentType("application/json"u8);
    ctx.Write(JsonSerializer.Serialize(new { message = "Hello, World!" }));
});

app.Get("/query", static ctx =>
{
    long.TryParse(ctx.TryGetQuery("age"u8, out var ageBytes) ? Encoding.UTF8.GetString(ageBytes) : null, out var age);
    var name = ctx.TryGetQuery("name"u8, out var nameBytes) ? Encoding.UTF8.GetString(nameBytes) : "";
    ctx.SetContentType("application/json"u8);
    ctx.Write(JsonSerializer.Serialize(new { name, age }));
});

app.Get("/route/:id", static ctx =>
{
    long.TryParse(Encoding.UTF8.GetString(ctx.RouteValue(0)), out var id);
    ctx.SetContentType("application/json"u8);
    ctx.Write(JsonSerializer.Serialize(new { id }));
});

app.Post("/json", static ctx =>
{
    try
    {
        using var doc = JsonDocument.Parse(ctx.Body.ToArray());
        long sum = 0;
        int count = 0;
        foreach (var v in doc.RootElement.GetProperty("values").EnumerateArray()) { sum += v.GetInt64(); count++; }
        ctx.SetContentType("application/json"u8);
        ctx.Write(JsonSerializer.Serialize(new { name = doc.RootElement.GetProperty("name").GetString(), count, sum }));
    }
    catch (Exception)
    {
        ctx.Status = 400;
    }
});

app.Get("/headers", static ctx =>
{
    var hasId = ctx.TryGetHeader("X-Bench-Id"u8, out var idBytes);
    var hasName = ctx.TryGetHeader("X-Bench-Name"u8, out var nameBytes);
    var id = hasId ? Encoding.UTF8.GetString(idBytes) : "";
    var name = hasName ? Encoding.UTF8.GetString(nameBytes) : "";
    ctx.SetHeader("X-Echo-Id"u8, hasId ? idBytes : ""u8);
    ctx.SetContentType("application/json"u8);
    ctx.Write(JsonSerializer.Serialize(new { id, name }));
});

app.Get("/cached-plaintext", static ctx =>
{
    ctx.SetContentType("text/plain; charset=utf-8"u8);
    ctx.Write(CachedPlaintext);
});

app.Get("/cached-query", ctx =>
{
    var rawName = ctx.TryGetQuery("name"u8, out var nameBytes) ? Encoding.UTF8.GetString(nameBytes) : "";
    var rawAge = ctx.TryGetQuery("age"u8, out var ageBytes) ? Encoding.UTF8.GetString(ageBytes) : null;
    ctx.SetContentType("application/json"u8);
    ctx.Write(CachedQuery(rawName, rawAge));
});

int.TryParse(Environment.GetEnvironmentVariable("PORT"), out var port);
app.Run(port == 0 ? 8080 : port);
