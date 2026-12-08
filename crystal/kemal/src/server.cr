require "kemal"\nrequire "json"

Kemal.config do |cfg|
  cfg.env = "production"
  cfg.serve_static = false
  cfg.logging = false
end

get "/" do |env|
  nil
end

get "/user/:id" do |env|
  env.params.url["id"]
end

post "/user" do |env|
  nil
end

Fiber::ExecutionContext.default.resize(maximum: System.cpu_count)
Kemal.run


BENCH_CACHED_QUERIES = {
  "abcdefgh" => "abcdefgh",
  "ijklmnop" => "ijklmnop",
  "qrstuvwx" => "qrstuvwx",
}

get "/bench/plaintext" do |env|
  "Hello, World!"
end

post "/bench/json" do |env|
  body = env.request.body
  body ? body.gets_to_end : "{}"
end

get "/bench/query" do |env|
  env.params.query["seed"]? || ""
end

get "/bench/path/:id" do |env|
  env.params.url["id"]
end

get "/bench/cached/plaintext" do |env|
  "Hello, World!"
end

get "/bench/cached/query" do |env|
  key = env.params.query["key"]? || ""
  BENCH_CACHED_QUERIES[key]? || halt(env, status_code: 404)
end
