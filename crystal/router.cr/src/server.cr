# disable logging
require "log"
Log.setup(:none)

require "router"

CACHED_QUERIES = {
  "abcdefgh" => "abcdefgh",
  "ijklmnop" => "ijklmnop",
  "qrstuvwx" => "qrstuvwx",
}

struct Server
  def draw_routes
    get "/" do |context, _|
      context.response.status_code = 200
      context
    end

    get "/user/:id" do |context, params|
      context.response.status_code = 200
      context.response.print params["id"].to_s
      context
    end

    post "/user" do |context, _|
      context.response.status_code = 200
      context
    end

    get "/bench/plaintext" do |context, _|
      context.response.content_type = "text/plain"
      context.response.print "Hello, World!"
      context
    end

    post "/bench/json" do |context, _|
      context.response.content_type = "application/json"
      context.response.print context.request.body.try(&.gets_to_end) || "{}"
      context
    end

    get "/bench/query" do |context, _|
      context.response.content_type = "text/plain"
      context.response.print context.request.query_params["seed"]? || ""
      context
    end

    get "/bench/path/:id" do |context, params|
      context.response.content_type = "text/plain"
      context.response.print params["id"]
      context
    end

    get "/bench/cached/plaintext" do |context, _|
      context.response.content_type = "text/plain"
      context.response.print "Hello, World!"
      context
    end

    get "/bench/cached/query" do |context, _|
      context.response.content_type = "text/plain"
      key = context.request.query_params["key"]? || ""
      value = CACHED_QUERIES[key]?
      if value
        context.response.print value
      else
        context.response.status_code = 404
      end
      context
    end
  end

  def initialize
    draw_routes
  end

  def run
    server = HTTP::Server.new(route_handler)
    server.bind_tcp("0.0.0.0", 3000, true)
    server.listen
  end

  include Router
end

Fiber::ExecutionContext.default.resize(maximum: System.cpu_count)
Server.new.run
