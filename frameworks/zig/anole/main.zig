const std = @import("std");
const anole = @import("anole");

const PostIn = struct { name: []const u8, values: []const i64 };

// The complete plaintext payload, prepared before the server starts accepting
// requests (a comptime constant in the binary); the handler only replays it.
const cached_plaintext = "Hello, World!";

fn plaintext(_: *anole.Request, res: *anole.Response) !void {
    res.body = "Hello, World!";
}

fn message(_: *anole.Request, res: *anole.Response) !void {
    try res.json(.{ .message = "Hello, World!" });
}

fn query(req: *anole.Request, res: *anole.Response) !void {
    const q = req.query;
    const age = std.fmt.parseInt(i64, q.get("age") orelse "0", 10) catch 0;
    try res.json(.{ .name = q.get("name") orelse "", .age = age });
}

fn route(req: *anole.Request, res: *anole.Response) !void {
    const id = req.params.getInt(i64, "id") orelse 0;
    try res.json(.{ .id = id });
}

fn postJson(req: *anole.Request, res: *anole.Response) !void {
    const body = try req.body() orelse "";
    const parsed = std.json.parseFromSliceLeaky(PostIn, req.arena, body, .{ .ignore_unknown_fields = true }) catch {
        res.status = .bad_request;
        return;
    };
    var sum: i64 = 0;
    for (parsed.values) |value| sum += value;
    try res.json(.{ .name = parsed.name, .count = parsed.values.len, .sum = sum });
}

fn headers(req: *anole.Request, res: *anole.Response) !void {
    const id = req.headers.get("X-Bench-Id") orelse "";
    try res.header("X-Echo-Id", id);
    try res.json(.{ .id = id, .name = req.headers.get("X-Bench-Name") orelse "" });
}

// --- cached routes ---

// Both cached routes use anole's native ResponseCache (anole.cached): it keeps
// the complete response - status, headers, body - per executor, bounded in
// entries and bytes and evicted least-recently-used first, and answers from
// memory without running the handler. Its key is the method, scheme, Host and
// full target (path and query as sent), which covers every query parameter of
// /cached-query. The ttl is long enough that entries never expire during a
// benchmark run, and max_entries is sized so the ~256-key load pool plus the
// random audit/probe traffic never evicts the working set. A hit replays the
// exact bytes the handler produced on the miss.
fn cachedPlaintext(_: *anole.Request, res: *anole.Response) !void {
    res.body = cached_plaintext;
}

fn cachedQuery(req: *anole.Request, res: *anole.Response) !void {
    // The same computation /query performs; anole.cached keeps its answer.
    const q = req.query;
    const age = std.fmt.parseInt(i64, q.get("age") orelse "0", 10) catch 0;
    try res.json(.{ .name = q.get("name") orelse "", .age = age });
}

pub fn main(init: std.process.Init) !void {
    const raw_port = init.environ_map.get("PORT") orelse "8080";
    const port = std.fmt.parseInt(u16, raw_port, 10) catch 8080;
    var app = try anole.App.init(init.gpa, .{});
    defer app.deinit();

    app.get("/plaintext", plaintext);
    app.get("/json", message);
    app.get("/query", query);
    app.get("/route/:id", route);
    app.post("/json", postJson);
    app.get("/headers", headers);
    app.get("/cached-plaintext", anole.cached(.{ .ttl = .fromSeconds(3600), .max_entries = 8192 }, cachedPlaintext));
    app.get("/cached-query", anole.cached(.{ .ttl = .fromSeconds(3600), .max_entries = 8192 }, cachedQuery));

    const address = try std.fmt.allocPrint(init.gpa, ":{d}", .{port});
    try app.listen(address);
}
