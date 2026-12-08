require "rack/app"

TEXT = "Hello, World!"
CACHE = {"abcdefgh" => "abcdefgh"}

class App < Rack::App
  get "" do
    ""
  end
  get "/user/:id" do
    params["id"]
  end
  post "/user" do
    ""
  end

  get "/bench/plaintext" do
    TEXT
  end
  post "/bench/json" do
    content_type "application/json"
    request.body.read
  end
  get "/bench/query" do
    params["seed"].to_s
  end
  get "/bench/path/:id" do
    params["id"]
  end
  get "/bench/cached/plaintext" do
    TEXT
  end
  get "/bench/cached/query" do
    CACHE.fetch(params["key"].to_s, "")
  end
end

run App
