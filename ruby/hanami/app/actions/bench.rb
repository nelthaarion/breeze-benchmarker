module Benchmark
  module Actions
    class Bench < Benchmark::Action
      TEXT = "Hello, World!"
      CACHE = {"abcdefgh" => "abcdefgh"}

      def handle(request, response)
        case request.path
        when "/bench/plaintext", "/bench/cached/plaintext"
          response.headers["content-type"] = "text/plain"
          response.body = TEXT
        when "/bench/json"
          response.headers["content-type"] = "application/json"
          response.body = request.body.read
        when "/bench/query"
          response.body = request.params[:seed].to_s
        when %r{\A/bench/path/(.+)\z}
          response.body = Regexp.last_match(1)
        when "/bench/cached/query"
          response.body = CACHE.fetch(request.params[:key].to_s, "")
        else
          response.status = 404
        end
      end
    end
  end
end
