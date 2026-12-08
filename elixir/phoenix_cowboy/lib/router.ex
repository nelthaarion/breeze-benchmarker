defmodule Server.Router do
  use Phoenix.Router

  get "/", Server.Controller, :index
  resources "/user", Server.Controller, only: [:show, :create]

  get "/bench/plaintext", Server.Controller, :plaintext
  post "/bench/json", Server.Controller, :json
  get "/bench/query", Server.Controller, :query
  get "/bench/path/:id", Server.Controller, :path
  get "/bench/cached/plaintext", Server.Controller, :cached_plaintext
  get "/bench/cached/query", Server.Controller, :cached_query
end
