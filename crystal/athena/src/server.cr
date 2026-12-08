require "athena"

Log.setup :none

CACHED_QUERIES = {
  "abcdefgh" => "abcdefgh",
  "ijklmnop" => "ijklmnop",
  "qrstuvwx" => "qrstuvwx",
}

class BenchmarkController < ATH::Controller
  private def text_response(body : String) : AHTTP::Response
    AHTTP::Response.new(body, headers: HTTP::Headers{"content-type" => "text/plain"})
  end

  @[ARTA::Get("/")]
  def root_get : AHTTP::Response
    text_response("")
  end

  @[ARTA::Post("/user")]
  def root_post : AHTTP::Response
    text_response("")
  end

  @[ARTA::Get("/user/{id<\\d+>}")]
  def user(id : Int32) : AHTTP::Response
    text_response(id.to_s)
  end

  @[ARTA::Get("/bench/plaintext")]
  def plaintext : AHTTP::Response
    text_response("Hello, World!")
  end

  @[ARTA::Post("/bench/json")]
  def json_workload(request : AHTTP::Request) : AHTTP::Response
    body = request.body.try(&.gets_to_end) || "{}"
    AHTTP::Response.new(body, headers: HTTP::Headers{"content-type" => "application/json"})
  end

  @[ARTA::Get("/bench/query")]
  def query_workload(request : AHTTP::Request) : AHTTP::Response
    text_response(request.query_params["seed"]? || "")
  end

  @[ARTA::Get("/bench/path/{id}")]
  def path_workload(id : String) : AHTTP::Response
    text_response(id)
  end

  @[ARTA::Get("/bench/cached/plaintext")]
  def cached_plaintext : AHTTP::Response
    text_response("Hello, World!")
  end

  @[ARTA::Get("/bench/cached/query")]
  def cached_query(request : AHTTP::Request) : AHTTP::Response
    value = CACHED_QUERIES[request.query_params["key"]? || ""]?
    return AHTTP::Response.new(
      status: HTTP::Status::NOT_FOUND,
      headers: HTTP::Headers{"content-type" => "text/plain"},
      body: ""
    ) unless value

    text_response(value)
  end
end

Fiber::ExecutionContext.default.resize(maximum: System.cpu_count)
ATH.run reuse_port: true
