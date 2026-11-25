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

    try server.run();
}
