using System.Text.Json;
using CallMeJerry;

var app = new JerryServer();

app.Get("/", static _ => { });
app.Get("/user/:id", static ctx => ctx.Write(ctx.RouteValue(0)));
app.Post("/user", static _ => { });

var cachedQueries = new Dictionary<string, byte[]>(StringComparer.Ordinal)
{
    ["abcdefgh"] = "abcdefgh"u8.ToArray(),
    ["ijklmnop"] = "ijklmnop"u8.ToArray(),
    ["qrstuvwx"] = "qrstuvwx"u8.ToArray()
};

app.Get("/bench/plaintext", static ctx =>
{
    ctx.SetContentType("text/plain"u8);
    ctx.Write("Hello, World!"u8);
});

app.Post("/bench/json", static ctx =>
{
    using var document = JsonDocument.Parse(ctx.Body.ToArray());
    ctx.SetContentType("application/json"u8);
    ctx.Write(Encoding.UTF8.GetBytes(document.RootElement.GetRawText()));
});

app.Get("/bench/query", static ctx =>
{
    ctx.SetContentType("text/plain"u8);
    if (ctx.TryGetQuery("seed"u8, out var seed))
        ctx.Write(seed);
});

app.Get("/bench/path/:id", static ctx =>
{
    ctx.SetContentType("text/plain"u8);
    ctx.Write(ctx.RouteValue("id"));
});

app.Get("/bench/cached/plaintext", static ctx =>
{
    ctx.SetContentType("text/plain"u8);
    ctx.Write("Hello, World!"u8);
});

app.Get("/bench/cached/query", ctx =>
{
    if (!ctx.TryGetQuery("key"u8, out var key))
    {
        ctx.Status = 404;
        return;
    }

    var lookup = Encoding.UTF8.GetString(key);
    if (!cachedQueries.TryGetValue(lookup, out var value))
    {
        ctx.Status = 404;
        return;
    }

    ctx.SetContentType("text/plain"u8);
    ctx.Write(value);
});

app.Run(3000);
