const std = @import("std");
const anole = @import("anole");

const Item = struct { id: i64, name: []const u8, value: i64, tags: [3][]const u8 };
const PostIn = struct { name: []const u8, values: []const i64 };

fn intParam(q: anytype, key: []const u8) i64 {
    const v = q.get(key) orelse return 0;
    return std.fmt.parseInt(i64, v, 10) catch 0;
}

fn plaintext(_: *anole.Request, res: *anole.Response) !void {
    res.content_type = .TEXT;
    res.body = "Hello, World!";
}

fn message(_: *anole.Request, res: *anole.Response) !void {
    try res.json(.{ .message = "Hello, World!" }, .{});
}

fn query(req: *anole.Request, res: *anole.Response) !void {
    const q = try req.query();
    try res.json(.{ .name = q.get("name") orelse "", .age = intParam(q, "age") }, .{});
}

fn route(req: *anole.Request, res: *anole.Response) !void {
    const id = std.fmt.parseInt(i64, req.params.get("id") orelse "0", 10) catch 0;
    try res.json(.{ .id = id }, .{});
}

fn postJson(req: *anole.Request, res: *anole.Response) !void {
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

fn headers(req: *anole.Request, res: *anole.Response) !void {
    const id = req.header("x-bench-id") orelse "";
    res.header("X-Echo-Id", id);
    try res.json(.{ .id = id, .name = req.header("x-bench-name") orelse "" }, .{});
}

fn large(req: *anole.Request, res: *anole.Response) !void {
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


pub const std_options = anole.std_options;

pub fn main(init: std.process.Init) !void {
    var app = try anole.App.init(init.gpa, .{});
    defer app.deinit();
    const port = init.environ_map.get("PORT") orelse "8080";
    const addr = try std.fmt.allocPrint(init.gpa, ":{s}", .{port});
    defer init.gpa.free(addr);

    app.get("/plaintext", plaintext);
    app.get("/json", message);
    app.get("/query", query);
    app.get("/route/:id", route);
    app.post("/json", postJson);
    app.get("/headers", headers);
    app.get("/large-json", large);

    try app.listen(addr);
}
