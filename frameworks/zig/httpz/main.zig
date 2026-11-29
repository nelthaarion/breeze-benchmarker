const std = @import("std");
const httpz = @import("httpz");

const PostIn = struct { name: []const u8, values: []const i64 };

fn intParam(q: anytype, key: []const u8) i64 {
    const v = q.get(key) orelse return 0;
    return std.fmt.parseInt(i64, v, 10) catch 0;
}

fn plaintext(_: *httpz.Request, res: *httpz.Response) !void {
    res.content_type = .TEXT;
    res.body = "Hello, World!";
}

fn message(_: *httpz.Request, res: *httpz.Response) !void {
    try res.json(.{ .message = "Hello, World!" }, .{});
}

fn query(req: *httpz.Request, res: *httpz.Response) !void {
    const q = try req.query();
    try res.json(.{ .name = q.get("name") orelse "", .age = intParam(q, "age") }, .{});
}

fn route(req: *httpz.Request, res: *httpz.Response) !void {
    const id = std.fmt.parseInt(i64, req.param("id") orelse "0", 10) catch 0;
    try res.json(.{ .id = id }, .{});
}

fn postJson(req: *httpz.Request, res: *httpz.Response) !void {
    const body = req.body() orelse {
        res.status = 400;
        return;
    };
    const parsed = std.json.parseFromSliceLeaky(PostIn, req.arena, body, .{ .ignore_unknown_fields = true }) catch {
        res.status = 400;
        return;
    };
    var sum: i64 = 0;
    for (parsed.values) |v| sum += v;
    try res.json(.{ .name = parsed.name, .count = parsed.values.len, .sum = sum }, .{});
}

fn headers(req: *httpz.Request, res: *httpz.Response) !void {
    const id = req.header("x-bench-id") orelse "";
    res.header("X-Echo-Id", id);
    try res.json(.{ .id = id, .name = req.header("x-bench-name") orelse "" }, .{});
}

// --- cached routes ---

// The complete plaintext payload, prepared before the server starts accepting
// requests (a static in the binary); the /cached-plaintext handler only replays it.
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

// A bounded, thread-safe cache of complete serialized JSON responses (httpz
// runs handlers on its worker pool, one thread per CPU). One arbitrary entry
// is evicted when the capacity is reached, which bounds memory; the benchmark's
// ~256-key working set never reaches it. Query values point into per-request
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

fn cachedPlaintext(_: *httpz.Request, res: *httpz.Response) !void {
    res.content_type = .TEXT;
    res.body = cached_plaintext;
}

fn cachedQuery(req: *httpz.Request, res: *httpz.Response) !void {
    const q = try req.query();
    const key = QueryKey{ .name = q.get("name") orelse "", .age = intParam(q, "age") };
    if (query_cache.get(req.conn.io, key)) |body| {
        // Hit: replay the cached serialized JSON verbatim.
        res.content_type = .JSON;
        res.body = body;
        return;
    }
    // Miss: build the response exactly like /query does (httpz's res.json
    // stringifies with std.json), keep it, then replay it.
    const body = try std.json.Stringify.valueAlloc(std.heap.smp_allocator, .{ .name = key.name, .age = key.age }, .{});
    try query_cache.put(std.heap.smp_allocator, req.conn.io, key, body);
    res.content_type = .JSON;
    res.body = body;
}


pub fn main(init: std.process.Init) !void {
    const allocator = std.heap.smp_allocator;
    const cpu_count = try std.Thread.getCpuCount();
    const port: u16 = if (init.environ_map.get("PORT")) |p| std.fmt.parseInt(u16, p, 10) catch 8080 else 8080;

    var server = try httpz.Server(void).init(init.io, allocator, .{
        .address = .all(port),
        .workers = .{ .count = @truncate(cpu_count) },
        .thread_pool = .{ .count = @truncate(cpu_count) },
    }, {});

    var router = try server.router(.{});
    query_cache = ResponseCache.init(allocator);
    router.get("/plaintext", plaintext, .{});
    router.get("/json", message, .{});
    router.get("/query", query, .{});
    router.get("/route/:id", route, .{});
    router.post("/json", postJson, .{});
    router.get("/headers", headers, .{});
    router.get("/cached-plaintext", cachedPlaintext, .{});
    router.get("/cached-query", cachedQuery, .{});

    try server.listen();
}
