Bundler.require :default

module Bench
  class BaseAPI < Grape::API
    get do
      body false
    end
  end

  class UserAPI < Grape::API
    get "/user/:id" do
      params[:id]
    end
    post "/user" do
      body false
    end
  end

  class WorkloadAPI < Grape::API
    get "/bench/plaintext" do
      header "Content-Type", "text/plain"
      "Hello, World!"
    end
    post "/bench/json" do
      header "Content-Type", "application/json"
      env["rack.input"].read
    end
    get "/bench/query" do
      params[:seed].to_s
    end
    get "/bench/path/:id" do
      params[:id]
    end
    get "/bench/cached/plaintext" do
      "Hello, World!"
    end
    get "/bench/cached/query" do
      params[:key] == "abcdefgh" ? "abcdefgh" : ""
    end
  end

  class API < Grape::API
    mount ::Bench::BaseAPI
    mount ::Bench::UserAPI
    mount ::Bench::WorkloadAPI
  end
end

Bench::API.compile!
run Bench::API
