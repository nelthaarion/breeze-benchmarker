defmodule Server do
  @cached_queries %{
    "abcdefgh" => "abcdefgh",
    "ijklmnop" => "ijklmnop",
    "qrstuvwx" => "qrstuvwx"
  }

  def init(%{method: "GET", path: "/"} = request, state) do
    {:ok, :cowboy_req.reply(200, %{}, "", request), state}
  end

  def init(%{method: "GET", path: "/user/" <> id} = request, state) do
    {:ok, :cowboy_req.reply(200, %{"content-type" => "text/plain"}, id, request), state}
  end

  def init(%{method: "POST", path: "/user"} = request, state) do
    {:ok, :cowboy_req.reply(200, %{}, "", request), state}
  end

  def init(%{method: "GET", path: "/bench/plaintext"} = request, state) do
    reply(request, 200, "Hello, World!", "text/plain", state)
  end

  def init(%{method: "POST", path: "/bench/json"} = request, state) do
    case read_full_body(request) do
      {:ok, body, request} -> reply(request, 200, body, "application/json", state)
    end
  end

  def init(%{method: "GET", path: "/bench/query"} = request, state) do
    seed = :proplists.get_value("seed", :cowboy_req.parse_qs(request), "")
    reply(request, 200, seed, "text/plain", state)
  end

  def init(%{method: "GET", bindings: %{id: id}, path: "/bench/path/" <> _} = request, state) do
    reply(request, 200, id, "text/plain", state)
  end

  def init(%{method: "GET", path: "/bench/cached/plaintext"} = request, state) do
    reply(request, 200, "Hello, World!", "text/plain", state)
  end

  def init(%{method: "GET", path: "/bench/cached/query"} = request, state) do
    key = :proplists.get_value("key", :cowboy_req.parse_qs(request), "")

    case Map.fetch(@cached_queries, key) do
      {:ok, value} -> reply(request, 200, value, "text/plain", state)
      :error -> reply(request, 404, "", "text/plain", state)
    end
  end

  def init(request, state) do
    {:ok, :cowboy_req.reply(404, %{}, "", request), state}
  end

  defp read_full_body(request, acc \\ []) do
    case :cowboy_req.read_body(request) do
      {:ok, body, request} ->
        {:ok, IO.iodata_to_binary([acc, body]), request}

      {:more, body, request} ->
        read_full_body(request, [acc, body])
    end
  end

  defp reply(request, status, body, content_type, state) do
    response = :cowboy_req.reply(status, %{"content-type" => content_type}, body, request)
    {:ok, response, state}
  end

  def routes do
    [
      {"/", __MODULE__, []},
      {"/user", __MODULE__, []},
      {"/user/:id", __MODULE__, []},
      {"/bench/plaintext", __MODULE__, []},
      {"/bench/json", __MODULE__, []},
      {"/bench/query", __MODULE__, []},
      {"/bench/path/:id", __MODULE__, []},
      {"/bench/cached/plaintext", __MODULE__, []},
      {"/bench/cached/query", __MODULE__, []}
    ]
  end
end
