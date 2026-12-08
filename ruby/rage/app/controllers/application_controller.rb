class ApplicationController < RageController::API
  def index
    head 200
  end

  def user
    render plain: params[:id]
  end

  def register_user
    head 200
  end

  def plaintext
    render plain: "Hello, World!"
  end

  def json_echo
    render body: request.raw_post, content_type: "application/json"
  end

  def query
    render plain: params[:seed].to_s
  end

  def path
    render plain: params[:id].to_s
  end

  def cached_plaintext
    render plain: "Hello, World!"
  end

  def cached_query
    render plain: (params[:key] == "abcdefgh" ? "abcdefgh" : "")
  end
end
