require "grip"

Log.setup :none

CACHED_QUERIES = {
  "abcdefgh" => "abcdefgh",
  "ijklmnop" => "ijklmnop",
  "qrstuvwx" => "qrstuvwx",
}

class IndexController
  include Grip::Controllers::HTTP

  def get(context : Context) : Context
    context.put_status(200).text("").halt
  end
end

class UserController
  include Grip::Controllers::HTTP

  def get(context : Context) : Context
    id = context.fetch_path_params["id"]
    context.text(id).halt
  end

  def post(context : Context) : Context
    context.put_status(200).text("").halt
  end
end

class BenchmarkPlaintextController
  include Grip::Controllers::HTTP

  def get(context : Context) : Context
    context.text("Hello, World!").halt
  end
end

class BenchmarkJSONController
  include Grip::Controllers::HTTP

  def post(context : Context) : Context
    body = context.request.body.try(&.gets_to_end) || "{}"
    context.put_resp_header("Content-Type", "application/json").send_resp(body).halt
  end
end

class BenchmarkQueryController
  include Grip::Controllers::HTTP

  def get(context : Context) : Context
    context.text(context.fetch_query_params["seed"]? || "").halt
  end
end

class BenchmarkPathController
  include Grip::Controllers::HTTP

  def get(context : Context) : Context
    context.text(context.fetch_path_params["id"]).halt
  end
end

class BenchmarkCachedPlaintextController
  include Grip::Controllers::HTTP

  def get(context : Context) : Context
    context.text("Hello, World!").halt
  end
end

class BenchmarkCachedQueryController
  include Grip::Controllers::HTTP

  def get(context : Context) : Context
    key = context.fetch_query_params["key"]? || ""
    if value = CACHED_QUERIES[key]?
      context.text(value).halt
    else
      context.put_status(404).text("").halt
    end
  end
end

class Application
  include Grip::Application

  property handlers : Array(HTTP::Handler) = [
    Grip::Handlers::HTTP.new,
  ] of HTTP::Handler

  def initialize
    get "/", IndexController

    get "/user/:id", UserController
    post "/user", UserController

    get "/bench/plaintext", BenchmarkPlaintextController
    post "/bench/json", BenchmarkJSONController
    get "/bench/query", BenchmarkQueryController
    get "/bench/path/:id", BenchmarkPathController
    get "/bench/cached/plaintext", BenchmarkCachedPlaintextController
    get "/bench/cached/query", BenchmarkCachedQueryController
  end
end

Fiber::ExecutionContext.default.resize(maximum: System.cpu_count)
Application.new.run
