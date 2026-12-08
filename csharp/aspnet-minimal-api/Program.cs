using System.IO;

var builder = WebApplication.CreateBuilder();
builder.WebHost.ConfigureKestrel(o => o.AddServerHeader = false);
builder.Logging.ClearProviders();

var app = builder.Build();

const string plain = "Hello, World!";
var cachedPlain = Results.Text(plain, "text/plain");
var cachedQueries = new Dictionary<string, string>(StringComparer.Ordinal)
{
    ["abcdefgh"] = "abcdefgh",
    ["ijklmnop"] = "ijklmnop",
    ["qrstuvwx"] = "qrstuvwx"
};

app.MapGet("/", () => Results.Text("", "text/plain"));
app.MapGet("/user/{id}", (string id) => Results.Text(id, "text/plain"));
app.MapPost("/user", () => Results.Text("", "text/plain"));

app.MapGet("/bench/plaintext", () => Results.Text(plain, "text/plain"));
app.MapPost("/bench/json", async (HttpRequest request) =>
{
    using var reader = new StreamReader(request.Body);
    var body = await reader.ReadToEndAsync();
    return Results.Text(body, "application/json");
});
app.MapGet("/bench/query", (HttpRequest request) =>
    Results.Text(request.Query["seed"].ToString(), "text/plain"));
app.MapGet("/bench/path/{id}", (string id) => Results.Text(id, "text/plain"));
app.MapGet("/bench/cached/plaintext", () => cachedPlain);
app.MapGet("/bench/cached/query", (HttpRequest request) =>
{
    var key = request.Query["key"].ToString();
    return cachedQueries.TryGetValue(key, out var value)
        ? Results.Text(value, "text/plain")
        : Results.NotFound();
});

app.Run();
