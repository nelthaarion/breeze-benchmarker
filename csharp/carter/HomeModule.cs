namespace web
{
    using System.IO;
    using System.Threading.Tasks;
    using Carter;
    using Microsoft.AspNetCore.Builder;
    using Microsoft.AspNetCore.Http;
    using Microsoft.AspNetCore.Routing;

    public class HomeModule : CarterModule
    {
        private static readonly IReadOnlyDictionary<string, string> CachedQueries = new Dictionary<string, string>
        {
            ["abcdefgh"] = "abcdefgh", ["ijklmnop"] = "ijklmnop", ["qrstuvwx"] = "qrstuvwx"
        };

        public override void AddRoutes(IEndpointRouteBuilder app)
        {
            app.MapGet("/", () => Task.CompletedTask);
            app.MapGet("/bench/plaintext", () => Results.Text("Hello, World!"));
            app.MapPost("/bench/json", async (HttpRequest request) =>
            {
                using var reader = new StreamReader(request.Body);
                var body = await reader.ReadToEndAsync();
                return Results.Text(body, "application/json");
            });
            app.MapGet("/bench/query", (HttpRequest request) => Results.Text(request.Query["seed"].ToString()));
            app.MapGet("/bench/path/{id}", (string id) => Results.Text(id));
            app.MapGet("/bench/cached/plaintext", () => Results.Text("Hello, World!"));
            app.MapGet("/bench/cached/query", (HttpRequest request) =>
            {
                var key = request.Query["key"].ToString();
                return CachedQueries.TryGetValue(key, out var value) ? Results.Text(value) : Results.NotFound();
            });
        }
    }
}