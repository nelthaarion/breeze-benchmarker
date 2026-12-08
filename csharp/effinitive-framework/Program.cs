using System.Text.Json;
using EffinitiveFramework.Core;

var app = EffinitiveApp.Create().UsePort(3000).MapEndpoints().Build();
await app.RunAsync();

public class RootEndpoint : NoRequestEndpointBase<string>
{
    protected override string Method => "GET";
    protected override string Route => "/";
    protected override string ContentType => "text/plain";
    public override ValueTask<string> HandleAsync(CancellationToken cancellationToken = default) => ValueTask.FromResult(string.Empty);
}

public class GetUserEndpoint : NoRequestEndpointBase<string>
{
    protected override string Method => "GET";
    protected override string Route => "/user/{id}";
    protected override string ContentType => "text/plain";
    public override ValueTask<string> HandleAsync(CancellationToken cancellationToken = default) => ValueTask.FromResult(HttpContext?.RouteValues?["id"] ?? string.Empty);
}

public class CreateUserEndpoint : NoRequestEndpointBase<string>
{
    protected override string Method => "POST";
    protected override string Route => "/user";
    protected override string ContentType => "text/plain";
    public override ValueTask<string> HandleAsync(CancellationToken cancellationToken = default) => ValueTask.FromResult(string.Empty);
}

public class BenchPlaintextEndpoint : NoRequestEndpointBase<string>
{
    protected override string Method => "GET"; protected override string Route => "/bench/plaintext"; protected override string ContentType => "text/plain";
    public override ValueTask<string> HandleAsync(CancellationToken cancellationToken = default) => ValueTask.FromResult("Hello, World!");
}
public class BenchCachedPlaintextEndpoint : NoRequestEndpointBase<string>
{
    protected override string Method => "GET"; protected override string Route => "/bench/cached/plaintext"; protected override string ContentType => "text/plain";
    private static readonly string Cached = "Hello, World!";
    public override ValueTask<string> HandleAsync(CancellationToken cancellationToken = default) => ValueTask.FromResult(Cached);
}
public class BenchPathEndpoint : NoRequestEndpointBase<string>
{
    protected override string Method => "GET"; protected override string Route => "/bench/path/{id}"; protected override string ContentType => "text/plain";
    public override ValueTask<string> HandleAsync(CancellationToken cancellationToken = default) => ValueTask.FromResult(HttpContext?.RouteValues?["id"]?.ToString() ?? "");
}
public class BenchQueryEndpoint : NoRequestEndpointBase<string>
{
    protected override string Method => "GET"; protected override string Route => "/bench/query"; protected override string ContentType => "text/plain";
    public override ValueTask<string> HandleAsync(CancellationToken cancellationToken = default) => ValueTask.FromResult(HttpContext?.Request.Query["seed"].ToString() ?? "");
}
public class BenchCachedQueryEndpoint : NoRequestEndpointBase<string>
{
    protected override string Method => "GET"; protected override string Route => "/bench/cached/query"; protected override string ContentType => "text/plain";
    private static readonly IReadOnlyDictionary<string, string> Cache = new Dictionary<string, string> { ["abcdefgh"]="abcdefgh", ["ijklmnop"]="ijklmnop", ["qrstuvwx"]="qrstuvwx" };
    public override ValueTask<string> HandleAsync(CancellationToken cancellationToken = default)
    {
        var key = HttpContext?.Request.Query["key"].ToString() ?? "";
        if (!Cache.TryGetValue(key, out var value))
        {
            HttpContext!.Response.StatusCode = StatusCodes.Status404NotFound;
            return ValueTask.FromResult(string.Empty);
        }
        return ValueTask.FromResult(value);
    }
}
public class BenchJsonEndpoint : NoRequestEndpointBase<string>
{
    protected override string Method => "POST"; protected override string Route => "/bench/json"; protected override string ContentType => "application/json";
    public override async ValueTask<string> HandleAsync(CancellationToken cancellationToken = default)
    {
        using var document = await JsonDocument.ParseAsync(HttpContext!.Request.Body, cancellationToken: cancellationToken);
        return document.RootElement.GetRawText();
    }
}