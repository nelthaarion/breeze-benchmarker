using System.Text;
using System.Text.Json;
using CallMeJerry;

var app = new JerryServer();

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

int.TryParse(Environment.GetEnvironmentVariable("PORT"), out var port);
app.Run(port == 0 ? 8080 : port);
