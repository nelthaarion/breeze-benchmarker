require "runcobo"
require "digest/sha256"

ENV["SKIP_LOG"] = "true"

class BaseAction
  protected def render_validation_errors(issues : Array(Runcobo::Validation::Issue), *, status_code : Int32) : HTTP::Server::Context
    render_json({errors: issues}, status_code: status_code == 422 ? 400 : status_code)
  end
end

CACHED_BENCH_QUERIES = {
  "abcdefgh" => "abcdefgh",
  "ijklmnop" => "ijklmnop",
  "qrstuvwx" => "qrstuvwx",
}

class Home::Index < BaseAction
  get "/"
  call do
    render_plain ""
  end
end

class Users::CreateUser < BaseAction
  post "/user"
  call do
    render_plain ""
  end
end

class Users::ShowUser < BaseAction
  get "/user/:id"
  call do
    render_plain request.route_params["id"]? || ""
  end
end

class Bench::Plaintext < BaseAction
  get "/bench/plaintext"
  call do
    render_plain "Hello, World!"
  end
end

class Bench::JSON < BaseAction
  post "/bench/json"
  call do
    context.response.content_type = "application/json"
    context.response.print raw_body || "{}"
    context
  end
end

class Bench::Query < BaseAction
  get "/bench/query"
  call do
    render_plain request.runcobo_input.query["seed"]? || ""
  end
end

class Bench::Path < BaseAction
  get "/bench/path/:id"
  call do
    render_plain request.route_params["id"]? || ""
  end
end

class Bench::CachedPlaintext < BaseAction
  get "/bench/cached/plaintext"
  call do
    render_plain "Hello, World!"
  end
end

class Bench::CachedQuery < BaseAction
  get "/bench/cached/query"
  call do
    key = request.runcobo_input.query["key"]? || ""
    if value = CACHED_BENCH_QUERIES[key]?
      render_plain value
    else
      render_plain "", status_code: 404
    end
  end
end

Fiber::ExecutionContext.default.resize(maximum: System.cpu_count)
Runcobo.start(reuse_port: true)
