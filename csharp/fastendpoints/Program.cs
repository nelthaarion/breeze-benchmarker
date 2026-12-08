using FastEndpoints;

var builder = WebApplication.CreateBuilder();
builder.Logging.ClearProviders(); //logging results in a ~95% perf drop
builder.Services.AddFastEndpoints();

var app = builder.Build();
app.UseFastEndpoints();
app.Run();

public class Home : EndpointWithoutRequest
{
    public override void Configure()
    {
        Get("/");
        AllowAnonymous();
    }

    public override Task HandleAsync(CancellationToken __)
    {
        HttpContext.Response.StatusCode = StatusCodes.Status200OK;
        return HttpContext.Response.WriteAsync("");
    }
}

public class UserById : EndpointWithoutRequest
{
    public override void Configure()
    {
        Get("/user/{id}");
        AllowAnonymous();
    }

    public override Task HandleAsync(CancellationToken __)
    {
        HttpContext.Response.StatusCode = StatusCodes.Status200OK;
        return HttpContext.Response.WriteAsync(
            HttpContext.Request.RouteValues["id"].ToString());
    }
}

public class User : EndpointWithoutRequest
{
    public override void Configure()
    {
        Post("/user");
        AllowAnonymous();
        Description(x => x.Accepts<object>("*/*"));
    }

    public override Task HandleAsync(CancellationToken __)
    {
        HttpContext.Response.StatusCode = StatusCodes.Status200OK;
        return HttpContext.Response.WriteAsync("");
    }
}


public class BenchPlaintext : EndpointWithoutRequest
{
    public override void Configure() { Get("/bench/plaintext"); AllowAnonymous(); }
    public override Task HandleAsync(CancellationToken ct) => HttpContext.Response.WriteAsync("Hello, World!", ct);
}
public class BenchCachedPlaintext : EndpointWithoutRequest
{
    private static readonly string Cached = "Hello, World!";
    public override void Configure() { Get("/bench/cached/plaintext"); AllowAnonymous(); }
    public override Task HandleAsync(CancellationToken ct) => HttpContext.Response.WriteAsync(Cached, ct);
}
public class BenchPath : EndpointWithoutRequest
{
    public override void Configure() { Get("/bench/path/{id}"); AllowAnonymous(); }
    public override Task HandleAsync(CancellationToken ct) => HttpContext.Response.WriteAsync(HttpContext.Request.RouteValues["id"]?.ToString() ?? "", ct);
}
public class BenchQuery : EndpointWithoutRequest
{
    public override void Configure() { Get("/bench/query"); AllowAnonymous(); }
    public override Task HandleAsync(CancellationToken ct) => HttpContext.Response.WriteAsync(HttpContext.Request.Query["seed"].ToString(), ct);
}
public class BenchCachedQuery : EndpointWithoutRequest
{
    private static readonly IReadOnlyDictionary<string,string> Cache = new Dictionary<string,string> { ["abcdefgh"]="abcdefgh", ["ijklmnop"]="ijklmnop", ["qrstuvwx"]="qrstuvwx" };
    public override void Configure() { Get("/bench/cached/query"); AllowAnonymous(); }
    public override Task HandleAsync(CancellationToken ct)
    {
        var key = HttpContext.Request.Query["key"].ToString();
        if (!Cache.TryGetValue(key, out var value)) { HttpContext.Response.StatusCode = 404; return Task.CompletedTask; }
        return HttpContext.Response.WriteAsync(value, ct);
    }
}
public class BenchJson : EndpointWithoutRequest
{
    public override void Configure() { Post("/bench/json"); AllowAnonymous(); }
    public override async Task HandleAsync(CancellationToken ct)
    {
        using var document = await System.Text.Json.JsonDocument.ParseAsync(HttpContext.Request.Body, cancellationToken: ct);
        HttpContext.Response.ContentType = "application/json";
        await HttpContext.Response.WriteAsync(document.RootElement.GetRawText(), ct);
    }
}
