using System.IO;
using Microsoft.AspNetCore.Mvc;

namespace web;

[ApiController]
public class Controller : ControllerBase
{
    private static readonly IReadOnlyDictionary<string, string> CachedQueries = new Dictionary<string, string>
    {
        ["abcdefgh"] = "abcdefgh", ["ijklmnop"] = "ijklmnop", ["qrstuvwx"] = "qrstuvwx"
    };

    [HttpGet("/")]
    public IActionResult GetHome() => Ok("");

    [HttpGet("/user/{id}")]
    public IActionResult GetUserById(string id) => Content(id, "text/plain");

    [HttpPost("/user")]
    public IActionResult GetUser() => Ok("");

    [HttpGet("/bench/plaintext")]
    public IActionResult Plaintext() => Content("Hello, World!", "text/plain");

    [HttpPost("/bench/json")]
    public async Task<IActionResult> JsonWorkload()
    {
        using var reader = new StreamReader(Request.Body);
        var body = await reader.ReadToEndAsync();
        return Content(body, "application/json");
    }

    [HttpGet("/bench/query")]
    public IActionResult QueryWorkload([FromQuery] string seed) => Content(seed ?? "", "text/plain");

    [HttpGet("/bench/path/{id}")]
    public IActionResult PathWorkload(string id) => Content(id, "text/plain");

    [HttpGet("/bench/cached/plaintext")]
    public IActionResult CachedPlaintext() => Content("Hello, World!", "text/plain");

    [HttpGet("/bench/cached/query")]
    public IActionResult CachedQuery([FromQuery] string key) =>
        CachedQueries.TryGetValue(key ?? "", out var value) ? Content(value, "text/plain") : NotFound();
}