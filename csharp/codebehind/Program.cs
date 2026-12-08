using System.Text.Json;

var builder = WebApplication.CreateBuilder();

builder.WebHost.ConfigureKestrel(c => c.AddServerHeader = false);
builder.Logging.ClearProviders();

builder.Services.AddCodeBehind();

var app = builder.Build();

var cachedQueries = new Dictionary<string, string>(StringComparer.Ordinal)
{
    ["abcdefgh"] = "abcdefgh",
    ["ijklmnop"] = "ijklmnop",
    ["qrstuvwx"] = "qrstuvwx"
};

app.Use(async (context, next) =>
{
    var request = context.Request;
    var response = context.Response;
    var path = request.Path.Value;

    if (request.Method == "GET" && path == "/bench/plaintext")
    {
        response.ContentType = "text/plain";
        await response.WriteAsync("Hello, World!");
        return;
    }

    if (request.Method == "POST" && path == "/bench/json")
    {
        using var document = await JsonDocument.ParseAsync(request.Body, cancellationToken: context.RequestAborted);
        response.ContentType = "application/json";
        await response.WriteAsync(document.RootElement.GetRawText(), context.RequestAborted);
        return;
    }

    if (request.Method == "GET" && path == "/bench/query")
    {
        response.ContentType = "text/plain";
        await response.WriteAsync(request.Query["seed"].ToString());
        return;
    }

    if (request.Method == "GET" && path?.StartsWith("/bench/path/", StringComparison.Ordinal) == true)
    {
        var id = path["/bench/path/".Length..];
        if (id.Length > 0 && !id.Contains('/'))
        {
            response.ContentType = "text/plain";
            await response.WriteAsync(id);
            return;
        }
    }

    if (request.Method == "GET" && path == "/bench/cached/plaintext")
    {
        response.ContentType = "text/plain";
        await response.WriteAsync("Hello, World!");
        return;
    }

    if (request.Method == "GET" && path == "/bench/cached/query")
    {
        var key = request.Query["key"].ToString();
        if (!cachedQueries.TryGetValue(key, out var value))
        {
            response.StatusCode = StatusCodes.Status404NotFound;
            return;
        }

        response.ContentType = "text/plain";
        await response.WriteAsync(value);
        return;
    }

    await next();
});

app.UseCodeBehindRoute();

app.Run();
