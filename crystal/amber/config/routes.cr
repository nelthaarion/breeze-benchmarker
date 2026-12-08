Amber::Server.configure do |app|
  pipeline :web do
  end

  routes :web do
    get "/", ApplicationController, :index
    get "/user/:id", ApplicationController, :get
    post "/user", ApplicationController, :create
    get "/bench/plaintext", ApplicationController, :plaintext
    post "/bench/json", ApplicationController, :json_workload
    get "/bench/query", ApplicationController, :query_workload
    get "/bench/path/:id", ApplicationController, :path_workload
    get "/bench/cached/plaintext", ApplicationController, :cached_plaintext
    get "/bench/cached/query", ApplicationController, :cached_query
  end
end
