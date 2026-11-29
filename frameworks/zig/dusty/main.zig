const std = @import("std");
const http = @import("dusty");

const PostIn = struct { name: []const u8, values: []const i64 };

fn intParam(q: anytype, key: []const u8) i64 {
    const value = q.get(key) orelse return 0;
    return std.fmt.parseInt(i64, value, 10) catch 0;
}

fn writeJson(allocator: std.mem.Allocator, res: *http.Response, value: anytype) !void {
    // std.json handles escaping of strings; Dusty's print() sets application/json.
    const body = try std.json.Stringify.valueAlloc(allocator, value, .{});
    try res.print(.json, "{s}", .{body});
}

fn plaintext(_: *http.Request, res: *http.Response) !void {
    try res.print(.text, "Hello, World!", .{});
}

fn message(req: *http.Request, res: *http.Response) !void {
    try writeJson(req.arena, res, .{ .message = "Hello, World!" });
}

fn query(req: *http.Request, res: *http.Response) !void {
    const q = req.query;
    try writeJson(req.arena, res, .{
        .name = q.get("name") orelse "",
        .age = intParam(q, "age"),
    });
}

fn route(req: *http.Request, res: *http.Response) !void {
    const id = std.fmt.parseInt(i64, req.params.get("id") orelse "0", 10) catch 0;
    try writeJson(req.arena, res, .{ .id = id });
}

fn postJson(req: *http.Request, res: *http.Response) !void {
    const body = try req.body() orelse "";
    const parsed = std.json.parseFromSliceLeaky(PostIn, req.arena, body, .{ .ignore_unknown_fields = true }) catch {
        res.status = .bad_request;
        return;
    };
    var sum: i64 = 0;
    for (parsed.values) |value| sum += value;
    try writeJson(req.arena, res, .{
        .name = parsed.name,
        .count = parsed.values.len,
        .sum = sum,
    });
}

fn headers(req: *http.Request, res: *http.Response) !void {
    const id = req.headers.get("X-Bench-Id") orelse "";
    try res.header("X-Echo-Id", id);
    try writeJson(req.arena, res, .{
        .id = id,
        .name = req.headers.get("X-Bench-Name") orelse "",
    });
}

// --- cached routes ---

// The complete plaintext payload, prepared before the server starts accepting
// requests (a comptime constant in the binary); the handler only replays it.
const cached_plaintext = "Hello, World!";

// The key covers every input the /cached-query response depends on: the exact
// name and the parsed age, the same two parameters /query reads.
const QueryKey = struct {
    name: []const u8,
    age: i64,
};

const QueryKeyContext = struct {
    pub fn hash(_: @This(), k: QueryKey) u64 {
        var h = std.hash.Wyhash.init(0x9a67);
        h.update(k.name);
        h.update(std.mem.asBytes(&k.age));
        return h.final();
    }
    pub fn eql(_: @This(), a: QueryKey, b: QueryKey) bool {
        return a.age == b.age and std.mem.eql(u8, a.name, b.name);
    }
};

const QueryCacheMap = std.HashMap(QueryKey, []const u8, QueryKeyContext, std.hash_map.default_max_load_percentage);

// A bounded, thread-safe cache of complete serialized JSON responses (dusty
// runs one coroutine executor per CPU). One arbitrary entry is evicted when
// the capacity is reached, which bounds memory; the benchmark's ~256-key
// working set never reaches it. Query values are views into per-request
// buffers, so the stored key owns a copy of the name.
const ResponseCache = struct {
    mu: std.Io.Mutex = .init,
    map: QueryCacheMap,

    const cap: usize = 8192;

    fn init(allocator: std.mem.Allocator) ResponseCache {
        return .{ .map = QueryCacheMap.init(allocator) };
    }

    fn get(self: *ResponseCache, io: std.Io, key: QueryKey) ?[]const u8 {
        self.mu.lockUncancelable(io);
        defer self.mu.unlock(io);
        return self.map.get(key);
    }

    fn put(self: *ResponseCache, allocator: std.mem.Allocator, io: std.Io, key: QueryKey, body: []const u8) !void {
        var owned = key;
        owned.name = try allocator.dupe(u8, key.name);
        self.mu.lockUncancelable(io);
        defer self.mu.unlock(io);
        if (self.map.count() >= cap) {
            // bound the cache: drop one arbitrary entry
            var it = self.map.iterator();
            if (it.next()) |entry| {
                _ = self.map.remove(entry.key_ptr.*);
            }
        }
        try self.map.put(owned, body);
    }
};

var query_cache: ResponseCache = undefined;

fn cachedPlaintext(_: *http.Request, res: *http.Response) !void {
    try res.print(.text, cached_plaintext, .{});
}

fn cachedQuery(req: *http.Request, res: *http.Response) !void {
    const q = req.query;
    const key = QueryKey{ .name = q.get("name") orelse "", .age = intParam(q, "age") };
    if (query_cache.get(req.io, key)) |body| {
        // Hit: replay the cached serialized JSON verbatim.
        try res.print(.json, "{s}", .{body});
        return;
    }
    // Miss: build the response exactly like /query does (writeJson serializes
    // with std.json into an owned allocation), keep it, then replay it.
    const body = try std.json.Stringify.valueAlloc(std.heap.smp_allocator, .{ .name = key.name, .age = key.age }, .{});
    try query_cache.put(std.heap.smp_allocator, req.io, key, body);
    try res.print(.json, "{s}", .{body});
}

pub fn main(init: std.process.Init) !void {
    const zio = @import("zio");
    var rt = try zio.Runtime.init(init.gpa, .{ .executors = .auto });
    defer rt.deinit();

    const raw_port = init.environ_map.get("PORT") orelse "8080";
    const port = std.fmt.parseInt(u16, raw_port, 10) catch 8080;
    var server = http.Server(void).init(init.gpa, rt.io(), .{
        .listeners = &.{.{
            .address = .{ .ip = try std.Io.net.IpAddress.parse("0.0.0.0", port) },
        }},
    }, {});
    defer server.deinit();

    server.router.get("/plaintext", plaintext);
    server.router.get("/json", message);
    server.router.get("/query", query);
    server.router.get("/route/:id", route);
    server.router.post("/json", postJson);
    server.router.get("/headers", headers);
    query_cache = ResponseCache.init(init.gpa);
    server.router.get("/cached-plaintext", cachedPlaintext);
    server.router.get("/cached-query", cachedQuery);

    try server.run();
}
