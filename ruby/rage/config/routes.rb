Rage.routes.draw do
  get "/", to: "application#index"
  get "/user/:id", to: "application#user"
  post "/user", to: "application#register_user"
  get "/bench/plaintext", to: "application#plaintext"
  post "/bench/json", to: "application#json_echo"
  get "/bench/query", to: "application#query"
  get "/bench/path/:id", to: "application#path"
  get "/bench/cached/plaintext", to: "application#cached_plaintext"
  get "/bench/cached/query", to: "application#cached_query"
end
