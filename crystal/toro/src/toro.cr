require "toro"

CACHED_QUERIES = {"abcdefgh" => "abcdefgh", "ijklmnop" => "ijklmnop", "qrstuvwx" => "qrstuvwx"}

class App < Toro::Router
  def routes
    get do
      context.response.print ""
    end

    on "user" do
      post do
        context.response.print ""
      end

      on :id do
        get do
          context.response.print inbox[:id]
        end
      end
    end

    on "bench" do
      on "plaintext" do
        get do
          context.response.content_type = "text/plain"
          context.response.print "Hello, World!"
        end
      end

      on "json" do
        post do
          context.response.content_type = "application/json"
          context.response.print context.request.body.try(&.gets_to_end) || "{}"
        end
      end

      on "query" do
        get do
          context.response.content_type = "text/plain"
          context.response.print context.request.query_params["seed"]? || ""
        end
      end

      on "path" do
        on :id do
          get do
            context.response.content_type = "text/plain"
            context.response.print inbox[:id]
          end
        end
      end

      on "cached" do
        on "plaintext" do
          get do
            context.response.content_type = "text/plain"
            context.response.print "Hello, World!"
          end
        end

        on "query" do
          get do
            context.response.content_type = "text/plain"
            key = context.request.query_params["key"]? || ""
            if value = CACHED_QUERIES[key]?
              context.response.print value
            else
              context.response.status_code = 404
            end
          end
        end
      end
    end
  end
end

Fiber::ExecutionContext.default.resize(maximum: System.cpu_count)

App.run do |server|
  server.listen "0.0.0.0", 3000, true
end
