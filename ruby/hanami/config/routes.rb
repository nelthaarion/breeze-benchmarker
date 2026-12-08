module Benchmark
  class Routes < Hanami::Routes
    root to: "index.empty"
    get "/user/:id", to: "user.get"
    post "/user", to: "index.empty"

    get "/bench/plaintext", to: "bench"
    post "/bench/json", to: "bench"
    get "/bench/query", to: "bench"
    get "/bench/path/:id", to: "bench"
    get "/bench/cached/plaintext", to: "bench"
    get "/bench/cached/query", to: "bench"
  end
end
