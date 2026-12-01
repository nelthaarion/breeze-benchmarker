// PLATFORM-OWNED. Entry point shared by every .NET ORM: Kestrel serves the fixed route set, parses
// the request, calls exactly one store method and writes the contract's JSON. The ORM's Store
// class is looked up by name ("Store") and created through its static Create(StoreConfig).
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.Hosting;

var builder = WebApplication.CreateBuilder(args);
int port = int.TryParse(Environment.GetEnvironmentVariable("PORT"), out var p) && p > 0 ? p : 8080;
var app = builder.Build();
app.Urls.Add($"http://*:{port}");

string url = Environment.GetEnvironmentVariable("DATABASE_URL") ?? "";
int pool = int.TryParse(Environment.GetEnvironmentVariable("DB_POOL_SIZE"), out var ps) && ps > 0 ? ps : 10;
var storeType = typeof(StoreConfig).Assembly.GetType("Store")
    ?? throw new InvalidOperationException("Store.cs must declare a public class Store implementing IStore");
IStore store = (IStore)(storeType.GetMethod("Create", new[] { typeof(StoreConfig) })
    ?? throw new InvalidOperationException("Store must declare: public static IStore Create(StoreConfig)"))
    .Invoke(null, new object[] { new StoreConfig(url, pool) })!;

var directBusy = new SemaphoreSlim(1, 1);

app.MapGet("/orm/single", (int? id) =>
{
    var u = store.Single(id ?? 0);
    return u is null ? Results.NotFound(new { error = "not found" }) : Results.Json(u);
});

app.MapGet("/orm/multiple", (int? limit, int? offset) =>
{
    int lim = limit is null or < 1 or > 100 ? 20 : limit.Value;
    return Results.Json(new { items = store.Multiple(lim, Math.Max(offset ?? 0, 0)) });
});

app.MapGet("/orm/complex", (string? country, int? min_views) =>
{
    var rows = store.Complex(country ?? "", min_views ?? 900);
    return Results.Json(new
    {
        items = rows.Select(r => new
        {
            post_id = r.id, title = r.title, views = r.views, author = r.author, comment_count = r.comment_count
        })
    });
});

app.MapPost("/orm/insert", (NewUser body) =>
{
    return Results.Json(new { id = store.Insert(body) }, statusCode: 201);
});

app.MapPost("/orm/bulk-insert", (BulkBody body) =>
{
    var users = body.users ?? new List<NewUser>();
    return Results.Json(new { inserted = store.BulkInsert(users) }, statusCode: 201);
});

app.MapPut("/orm/update", (UpdateBody body) =>
{
    return Results.Json(new { updated = store.Update(body.user_id) });
});

app.MapDelete("/orm/delete", (int? id) =>
{
    return Results.Json(new { deleted = store.Delete(id ?? 0) });
});

app.MapGet("/orm/relations", (int? user_id) =>
{
    var u = store.Relations(user_id ?? 0);
    return u is null ? Results.NotFound(new { error = "not found" }) : Results.Json(u);
});

app.MapPost("/_bench/run", async (HttpContext ctx, DirectCommand command) =>
{
    if (!directBusy.Wait(0))
    {
        return Results.Json(new { error = "direct run already active" }, statusCode: 409);
    }
    try
    {
        DirectSummary summary = await Task.Run(() => Direct.Run(store, command, ctx.RequestAborted));
        return Results.Json(summary);
    }
    catch (InvalidCommandException e)
    {
        return Results.Json(new { error = e.Message }, statusCode: 400);
    }
    finally
    {
        directBusy.Release();
    }
});

app.Run();

public sealed record BulkBody(List<NewUser>? users);

public sealed record UpdateBody(int user_id);
