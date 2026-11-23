using System.Text.Json;
using CallMeJerry;

var app = new JerryServer();

app.Get("/plaintext", static ctx => { ctx.ContentType("text/plain; charset=utf-8"); ctx.Write("Hello, World!"); });

app.Get("/json", static ctx => { ctx.ContentType("application/json"); ctx.Write(JsonSerializer.Serialize(new { message = "Hello, World!" })); });

app.Get("/query", static ctx =>
{
    long.TryParse(ctx.Query("age"), out var age);
    ctx.ContentType("application/json");
    ctx.Write(JsonSerializer.Serialize(new { name = ctx.Query("name") ?? "", age }));
});

app.Get("/route/:id", static ctx =>
{
    long.TryParse(ctx.RouteValue(0), out var id);
    ctx.ContentType("application/json");
    ctx.Write(JsonSerializer.Serialize(new { id }));
});

app.Post("/json", static ctx =>
{
    try
    {
        using var doc = JsonDocument.Parse(ctx.Body());
        long sum = 0;
        int count = 0;
        foreach (var v in doc.RootElement.GetProperty("values").EnumerateArray()) { sum += v.GetInt64(); count++; }
        ctx.ContentType("application/json");
        ctx.Write(JsonSerializer.Serialize(new { name = doc.RootElement.GetProperty("name").GetString(), count, sum }));
    }
    catch (Exception)
    {
        ctx.Status(400);
    }
});

app.Get("/headers", static ctx =>
{
    var id = ctx.Header("X-Bench-Id") ?? "";
    ctx.SetHeader("X-Echo-Id", id);
    ctx.ContentType("application/json");
    ctx.Write(JsonSerializer.Serialize(new { id, name = ctx.Header("X-Bench-Name") ?? "" }));
});

app.Get("/large-json", static ctx =>
{
    long.TryParse(ctx.Query("n"), out var n);
    long.TryParse(ctx.Query("seed"), out var seed);
    if (n < 0 || n > 1_000_000) n = 0;
    var tags = new[] { "a", "b", "c" };
    var items = new object[n];
    for (var i = 0; i < n; i++) items[i] = new { id = i, name = "item-" + i, value = seed + 2L * i, tags };
    ctx.ContentType("application/json");
    ctx.Write(JsonSerializer.Serialize(items));
});

int.TryParse(Environment.GetEnvironmentVariable("PORT"), out var port);
app.Run(port == 0 ? 8080 : port);
