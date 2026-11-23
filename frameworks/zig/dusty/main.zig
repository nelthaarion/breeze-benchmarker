const std = @import("std");
const http = @import("dusty");

const Item = struct { id: i64, name: []const u8, value: i64, tags: [3][]const u8 };
const PostIn = struct { name: []const u8, values: []const i64 };

fn intParam(q: anytype, key: []const u8) i64 {
    const v = q.get(key) orelse return 0;
    return std.fmt.parseInt(i64, v, 10) catch 0;
}

fn plaintext(_: *http.Request, res: *http.Response) !void {
    res.content_type = .TEXT;
    res.body = "Hello, World!";
}

fn message(_: *http.Request, res: *http.Response) !void {
    try res.json(.{ .message = "Hello, World!" }, .{});
}

fn query(req: *http.Request, res: *http.Response) !void {
    const q = try req.query();
    try res.json(.{ .name = q.get("name") orelse "", .age = intParam(q, "age") }, .{});
}

fn route(req: *http.Request, res: *http.Response) !void {
    const id = std.fmt.parseInt(i64, req.param("id") orelse "0", 10) catch 0;
    try res.json(.{ .id = id }, .{});
}

fn postJson(req: *http.Request, res: *http.Response) !void {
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

fn headers(req: *http.Request, res: *http.Response) !void {
    const id = req.header("x-bench-id") orelse "";
    res.header("X-Echo-Id", id);
    try res.json(.{ .id = id, .name = req.header("x-bench-name") orelse "" }, .{});
}

fn large(req: *http.Request, res: *http.Response) !void {
    const q = try req.query();
    var n = intParam(q, "n");
    const seed = intParam(q, "seed");
    if (n < 0 or n > 1_000_000) n = 0;
    const items = try req.arena.alloc(Item, @intCast(n));
    for (items, 0..) |*it, i| {
        const k: i64 = @intCast(i);
        it.* = .{ .id = k, .name = try std.fmt.allocPrint(req.arena, "item-{d}", .{k}), .value = seed + 2 * k, .tags = .{ "a", "b", "c" } };
    }
    try res.json(items, .{});
}


pub fn main(init: std.process.Init) !void {
    const zio = @import("zio");
    var rt = try zio.Runtime.init(init.gpa, .{ .executors = .auto });
    defer rt.deinit();
    const port: u16 = if (init.environ_map.get("PORT")) |p| std.fmt.parseInt(u16, p, 10) catch 8080 else 8080;

    var server = http.Server(void).init(init.gpa, rt.io(), .{
        .listeners = &.{
            .{ .address = .{ .ip = try std.Io.net.IpAddress.parse("0.0.0.0", port) } },
        },
    }, {});
    defer server.deinit();

    server.router.get("/plaintext", plaintext);
    server.router.get("/json", message);
    server.router.get("/query", query);
    server.router.get("/route/:id", route);
    server.router.post("/json", postJson);
    server.router.get("/headers", headers);
    server.router.get("/large-json", large);

    try server.run();
}
