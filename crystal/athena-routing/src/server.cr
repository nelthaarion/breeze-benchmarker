require "http/server"
require "athena-routing"

CACHED_QUERIES = {"abcdefgh" => "abcdefgh", "ijklmnop" => "ijklmnop", "qrstuvwx" => "qrstuvwx"}

handler = ART::RoutingHandler.new

handler.add "root", ART::Route.new("/", methods: "GET") do |ctx, _|
end

handler.add "user", ART::Route.new("/user/{id<\\d+>}", methods: "GET") do |ctx, params|
  ctx.response << params["id"].not_nil!
  nil
end

handler.add "new_user", ART::Route.new("/user", methods: "POST") do |ctx, _|
end

handler.add "bench_plaintext", ART::Route.new("/bench/plaintext", methods: "GET") do |ctx, _|
  ctx.response.content_type = "text/plain"
  ctx.response << "Hello, World!"
  nil
end

handler.add "bench_json", ART::Route.new("/bench/json", methods: "POST") do |ctx, _|
  ctx.response.content_type = "application/json"
  ctx.response << (ctx.request.body.try(&.gets_to_end) || "{}")
  nil
end

handler.add "bench_query", ART::Route.new("/bench/query", methods: "GET") do |ctx, _|
  ctx.response.content_type = "text/plain"
  ctx.response << (ctx.request.query_params["seed"]? || "")
  nil
end

handler.add "bench_path", ART::Route.new("/bench/path/{id}", methods: "GET") do |ctx, params|
  ctx.response.content_type = "text/plain"
  ctx.response << params["id"].not_nil!
  nil
end

handler.add "bench_cached_plaintext", ART::Route.new("/bench/cached/plaintext", methods: "GET") do |ctx, _|
  ctx.response.content_type = "text/plain"
  ctx.response << "Hello, World!"
  nil
end

handler.add "bench_cached_query", ART::Route.new("/bench/cached/query", methods: "GET") do |ctx, _|
  ctx.response.content_type = "text/plain"
  if value = CACHED_QUERIES[ctx.request.query_params["key"]? || ""]?
    ctx.response << value
  else
    ctx.response.status_code = 404
  end
  nil
end

Fiber::ExecutionContext.default.resize(maximum: System.cpu_count)
server = HTTP::Server.new([handler.compile])
server.bind_tcp host: "0.0.0.0", port: 3000, reuse_port: true
server.listen
