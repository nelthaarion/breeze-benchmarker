class ApplicationController < Amber::Controller::Base
  CACHED_QUERIES = {
    "abcdefgh" => "abcdefgh",
    "ijklmnop" => "ijklmnop",
    "qrstuvwx" => "qrstuvwx",
  }

  def index
    ""
  end

  def get
    params[:id]
  end

  def create
    ""
  end

  def plaintext
    response.content_type = "text/plain"
    "Hello, World!"
  end

  def json_workload
    response.content_type = "application/json"
    request.body.try(&.gets_to_end) || "{}"
  end

  def query_workload
    response.content_type = "text/plain"
    request.query_params["seed"]? || ""
  end

  def path_workload
    response.content_type = "text/plain"
    params[:id]
  end

  def cached_plaintext
    response.content_type = "text/plain"
    "Hello, World!"
  end

  def cached_query
    response.content_type = "text/plain"
    key = request.query_params["key"]? || ""
    if value = CACHED_QUERIES[key]?
      value
    else
      response.status_code = 404
      ""
    end
  end
end
