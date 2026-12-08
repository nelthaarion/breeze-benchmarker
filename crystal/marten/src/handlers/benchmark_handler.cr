CACHED_QUERIES = {
  "abcdefgh" => "abcdefgh",
  "ijklmnop" => "ijklmnop",
  "qrstuvwx" => "qrstuvwx",
}

class BenchmarkPlaintextHandler < Marten::Handler
  def get
    respond "Hello, World!", content_type: "text/plain"
  end
end

class BenchmarkJSONHandler < Marten::Handler
  def post
    respond request.body, content_type: "application/json"
  end
end

class BenchmarkQueryHandler < Marten::Handler
  def get
    respond request.query_params["seed"]? || "", content_type: "text/plain"
  end
end

class BenchmarkPathHandler < Marten::Handler
  def get
    respond params["id"].to_s, content_type: "text/plain"
  end
end

class BenchmarkCachedPlaintextHandler < Marten::Handler
  def get
    respond "Hello, World!", content_type: "text/plain"
  end
end

class BenchmarkCachedQueryHandler < Marten::Handler
  def get
    value = CACHED_QUERIES[request.query_params["key"]? || ""]?
    return respond "", status: 404, content_type: "text/plain" unless value

    respond value, content_type: "text/plain"
  end
end
