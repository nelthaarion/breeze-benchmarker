require "kemal"

Kemal.config do |cfg|
  cfg.env = "production"
  cfg.serve_static = false
  cfg.logging = false
end

BENCH_CACHED_QUERIES = {
  "abcdefgh" => "abcdefgh",
  "ijklmnop" => "ijklmnop",
  "qrstuvwx" => "qrstuvwx",
}

get "/" do |_env|
  ""
end

get "/user/:id" do |env|
  env.params.url["id"]
end

post "/user" do |_env|
  ""
end

get "/bench/plaintext" do |env|
  env.response.content_type = "text/plain"
  "Hello, World!"
end

post "/bench/json" do |env|
  env.response.content_type = "application/json"
  env.request.body.try(&.gets_to_end) || "{}"
end

get "/bench/query" do |env|
  env.response.content_type = "text/plain"
  env.params.query["seed"]? || ""
end

get "/bench/path/:id" do |env|
  env.response.content_type = "text/plain"
  env.params.url["id"]
end

get "/bench/cached/plaintext" do |env|
  env.response.content_type = "text/plain"
  "Hello, World!"
end

get "/bench/cached/query" do |env|
  env.response.content_type = "text/plain"
  key = env.params.query["key"]? || ""
  if value = BENCH_CACHED_QUERIES[key]?
    value
  else
    halt(env, status_code: 404)
  end
end

Fiber::ExecutionContext.default.resize(maximum: System.cpu_count)
Kemal.run
