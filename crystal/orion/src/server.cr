require "orion"

CACHED_QUERIES = {"abcdefgh" => "abcdefgh", "ijklmnop" => "ijklmnop", "qrstuvwx" => "qrstuvwx"}

router MyApplication do
  get "/", ->(context : Context) do
    context.response.print ""
  end

  get "/user/:id", ->(context : Context) do
    context.response.print context.request.path_params["id"]
  end

  post "/user", ->(context : Context) do
    context.response.print ""
  end

  get "/bench/plaintext", ->(context : Context) do
    context.response.content_type = "text/plain"
    context.response.print "Hello, World!"
  end

  post "/bench/json", ->(context : Context) do
    context.response.content_type = "application/json"
    context.response.print context.request.body.try(&.gets_to_end) || "{}"
  end

  get "/bench/query", ->(context : Context) do
    context.response.content_type = "text/plain"
    context.response.print context.request.query_params["seed"]? || ""
  end

  get "/bench/path/:id", ->(context : Context) do
    context.response.content_type = "text/plain"
    context.response.print context.request.path_params["id"]
  end

  get "/bench/cached/plaintext", ->(context : Context) do
    context.response.content_type = "text/plain"
    context.response.print "Hello, World!"
  end

  get "/bench/cached/query", ->(context : Context) do
    context.response.content_type = "text/plain"
    key = context.request.query_params["key"]? || ""
    if value = CACHED_QUERIES[key]?
      context.response.print value
    else
      context.response.status_code = 404
    end
  end
end

Fiber::ExecutionContext.default.resize(maximum: System.cpu_count)
MyApplication.start(workers: System.cpu_count, host: "0.0.0.0", port: 3000, reuse_port: true)
