// PLATFORM-OWNED. The store contract shared by every .NET ORM: one method call per HTTP request.
// The HTTP layer (Program.cs) parses the request, calls exactly one method and writes the
// contract's JSON. An ORM contributes Store.cs with
//
//     public class Store : IStore
//     {
//         public static IStore Create(StoreConfig cfg) { ... }
//     }
//
// and only ever sees StoreConfig (database URL + the platform pool size); never the environment.
// The methods are synchronous and must be safe to call from several driver threads.
using System.Text.RegularExpressions;

#pragma warning disable CS1591 // no XML docs on the shared contract types

public interface IStore
{
    User? Single(int id);
    List<User> Multiple(int limit, int offset);
    List<ComplexRow> Complex(string country, int minViews);
    int Insert(NewUser u);
    int BulkInsert(List<NewUser> users);
    long Update(int userId);
    long Delete(int id);
    UserWithPosts? Relations(int userId);
}

public sealed record User(int id, string name, string email, string country, int age);

public sealed record NewUser(string name, string email, string country, int age);

public sealed record ComplexRow(int id, string title, int views, string author, int comment_count);

public sealed record Comment(int id, string body);

public sealed record Post(int id, string title, List<Comment> comments);

public sealed class UserWithPosts
{
    public int id { get; set; }
    public string name { get; set; } = "";
    public string email { get; set; } = "";
    public string country { get; set; } = "";
    public int age { get; set; }
    public List<Post> posts { get; set; } = new();
}

public sealed class StoreConfig
{
    public string Url { get; }
    public int PoolSize { get; }

    public StoreConfig(string url, int poolSize)
    {
        Url = url;
        PoolSize = poolSize;
    }

    /// postgres://user:pass@host:port/db -> Npgsql key/value connection string with the platform pool.
    public string ConnectionString()
    {
        var uri = new Uri(Url);
        string[] userinfo = (uri.UserInfo ?? "").Split(':', 2);
        string user = Uri.UnescapeDataString(userinfo[0]);
        string pass = userinfo.Length > 1 ? Uri.UnescapeDataString(userinfo[1]) : "";
        string db = uri.AbsolutePath.Trim('/');
        int port = uri.Port > 0 ? uri.Port : 5432;
        return $"Host={uri.Host};Port={port};Database={db};Username={user};Password={pass}" +
               $";Maximum Pool Size={PoolSize};Minimum Pool Size={PoolSize}";
    }
}

public static class CanonicalSql
{
    private static readonly Dictionary<string, Dictionary<string, string>> Queries = LoadQueries();
    private static readonly Regex RePlaceholder = new Regex(@"\$\d+", RegexOptions.Compiled);
    private static readonly Regex ReParam = new Regex(@"\$(\d+)", RegexOptions.Compiled);

    /// The canonical statement (placeholders $1, $2, ...) of an ORM endpoint. ORMs that run a query
    /// through their raw-SQL facility must use this text; the engine verifies against PostgreSQL
    /// that every ORM executes the same queries.
    public static string Sql(string endpoint, string name)
    {
        if (!Queries.TryGetValue(endpoint, out var stmts) || !stmts.TryGetValue(name, out var sql))
        {
            throw new InvalidOperationException($"unknown canonical query {endpoint}/{name}");
        }
        return sql;
    }

    /// $1, $2, ... -> ? (canonical SQL uses each parameter once, in order).
    public static string Qmarks(string sql) => RePlaceholder.Replace(sql, "?");

    /// $1, $2, ... -> {0}, {1}, ... for raw SQL APIs with positional placeholders.
    public static string Positional(string sql) => ReParam.Replace(sql, m => $"{{{int.Parse(m.Groups[1].Value) - 1}}}");

    private static Dictionary<string, Dictionary<string, string>> LoadQueries()
    {
        string path = File.Exists("/app/queries.json") ? "/app/queries.json" : "queries.json";
        using var stream = File.OpenRead(path);
        using var reader = new StreamReader(stream);
        var doc = System.Text.Json.JsonDocument.Parse(reader.ReadToEnd()).RootElement;
        var out_ = new Dictionary<string, Dictionary<string, string>>();
        foreach (var ep in doc.GetProperty("endpoints").EnumerateObject())
        {
            var stmts = new Dictionary<string, string>();
            foreach (var stmt in ep.Value.EnumerateArray())
            {
                stmts[stmt.GetProperty("name").GetString()!] = stmt.GetProperty("sql").GetString()!;
            }
            out_[ep.Name] = stmts;
        }
        return out_;
    }
}
