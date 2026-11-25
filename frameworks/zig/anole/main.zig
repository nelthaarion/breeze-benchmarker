const std = @import("std");
const anole = @import("anole");

const PostIn = struct { name: []const u8, values: []const i64 };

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

    const address = try std.fmt.allocPrint(init.gpa, ":{d}", .{port});
    try app.listen(address);
}
