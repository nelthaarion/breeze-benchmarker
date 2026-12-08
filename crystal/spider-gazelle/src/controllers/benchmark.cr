CACHED_QUERIES = {
  "abcdefgh" => "abcdefgh",
  "ijklmnop" => "ijklmnop",
  "qrstuvwx" => "qrstuvwx",
}

class Benchmark < Application
  base "/bench"

  @[AC::Route::GET("/plaintext", content_type: "text/plain")]
  def plaintext : String
    "Hello, World!"
  end

  @[AC::Route::POST("/json", body: :body, content_type: "application/json")]
  def json_workload(body : IO) : String
    body.gets_to_end
  end

  @[AC::Route::GET("/query", content_type: "text/plain")]
  def query_workload(seed : String) : String
    seed
  end

  @[AC::Route::GET("/path/:id", content_type: "text/plain")]
  def path_workload(id : String) : String
    id
  end

  @[AC::Route::GET("/cached/plaintext", content_type: "text/plain")]
  def cached_plaintext : String
    "Hello, World!"
  end

  @[AC::Route::GET("/cached/query", content_type: "text/plain")]
  def cached_query(key : String)
    if value = CACHED_QUERIES[key]?
      value
    else
      head :not_found
    end
  end
end
