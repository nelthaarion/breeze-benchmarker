using System.Text;
using System.Text.Json;

using GenHTTP.Api.Content;
using GenHTTP.Api.Infrastructure;
using GenHTTP.Api.Protocol;

using GenHTTP.Modules.IO;

namespace web;

internal sealed class BenchmarkHandler : IHandler
{
    private static readonly ReadOnlyMemory<byte> EmptyContent = new();
    private static readonly ReadOnlyMemory<byte> Plaintext = "Hello, World!"u8.ToArray();
    private static readonly ReadOnlyMemory<byte> CachedQueryA = "abcdefgh"u8.ToArray();
    private static readonly ReadOnlyMemory<byte> CachedQueryB = "ijklmnop"u8.ToArray();
    private static readonly ReadOnlyMemory<byte> CachedQueryC = "qrstuvwx"u8.ToArray();

    public ValueTask PrepareAsync(IServer server) => new();

    public async ValueTask<IResponse> HandleAsync(IRequest request)
    {
        var method = request.Header.Method;
        var path = request.Header.Target.AsString();

        if (method == RequestMethod.Get && path == "/")
            return Reply(request, EmptyContent, ContentType.TextPlain);

        if (method == RequestMethod.Get && path.StartsWith("/user/", StringComparison.Ordinal))
            return Reply(request, Encoding.UTF8.GetBytes(path["/user/".Length..]), ContentType.TextPlain);

        if (method == RequestMethod.Post && path == "/user")
            return Reply(request, EmptyContent, ContentType.TextPlain);

        if (method == RequestMethod.Get && path == "/bench/plaintext")
            return Reply(request, Plaintext, ContentType.TextPlain);

        if (method == RequestMethod.Post && path == "/bench/json")
        {
            var body = request.GetBody();
            if (body == null)
                return Reply(request, EmptyContent, ContentType.ApplicationJson, ResponseStatus.BadRequest);

            var memory = await body.AsMemoryAsync();
            using var document = JsonDocument.Parse(memory);
            return Reply(request, Encoding.UTF8.GetBytes(document.RootElement.GetRawText()), ContentType.ApplicationJson);
        }

        if (method == RequestMethod.Get && path == "/bench/query")
        {
            return TryQuery(request, "seed"u8, out var seed)
                ? Reply(request, seed, ContentType.TextPlain)
                : Reply(request, EmptyContent, ContentType.TextPlain);
        }

        if (method == RequestMethod.Get && path.StartsWith("/bench/path/", StringComparison.Ordinal))
        {
            var id = path["/bench/path/".Length..];
            return id.Length > 0 && !id.Contains('/')
                ? Reply(request, Encoding.UTF8.GetBytes(id), ContentType.TextPlain)
                : Reply(request, EmptyContent, ContentType.TextPlain, ResponseStatus.NotFound);
        }

        if (method == RequestMethod.Get && path == "/bench/cached/plaintext")
            return Reply(request, Plaintext, ContentType.TextPlain);

        if (method == RequestMethod.Get && path == "/bench/cached/query")
        {
            if (!TryQuery(request, "key"u8, out var key))
                return Reply(request, EmptyContent, ContentType.TextPlain, ResponseStatus.NotFound);

            var keySpan = key.Span;
            if (keySpan.SequenceEqual("abcdefgh"u8))
                return Reply(request, CachedQueryA, ContentType.TextPlain);
            if (keySpan.SequenceEqual("ijklmnop"u8))
                return Reply(request, CachedQueryB, ContentType.TextPlain);
            if (keySpan.SequenceEqual("qrstuvwx"u8))
                return Reply(request, CachedQueryC, ContentType.TextPlain);

            return Reply(request, EmptyContent, ContentType.TextPlain, ResponseStatus.NotFound);
        }

        return Reply(request, EmptyContent, ContentType.TextPlain, ResponseStatus.NotFound);
    }

    private static bool TryQuery(IRequest request, ReadOnlySpan<byte> name, out ReadOnlyMemory<byte> value)
    {
        var query = request.Header.Query;
        for (var i = 0; i < query.Count; i++)
        {
            var entry = query.GetMemoryEntry(i);
            if (entry.Key.Span.SequenceEqual(name))
            {
                value = entry.Value;
                return true;
            }
        }

        value = default;
        return false;
    }

    private static IResponse Reply(
        IRequest request,
        ReadOnlyMemory<byte> content,
        ContentType contentType,
        ResponseStatus status = ResponseStatus.Ok)
    {
        var response = request.Respond().Status(status);
        if (status != ResponseStatus.NotFound || !content.IsEmpty)
            response.Content(content, contentType);

        return response.Build();
    }
}
