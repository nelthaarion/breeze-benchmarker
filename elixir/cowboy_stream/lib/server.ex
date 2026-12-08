defmodule Server do
  @behaviour :cowboy_stream

  @cached_queries %{
    "abcdefgh" => "abcdefgh",
    "ijklmnop" => "ijklmnop",
    "qrstuvwx" => "qrstuvwx"
  }

  @impl :cowboy_stream
  def init(_stream_id, %{method: "GET", path: "/"} = _request, _opts) do
    {response("", "text/plain"), %{}}
  end

  def init(_stream_id, %{method: "GET", path: "/user/" <> id}, _opts) do
    {response(id, "text/plain"), %{}}
  end

  def init(_stream_id, %{method: "POST", path: "/user"}, _opts) do
    {response("", "text/plain"), %{}}
  end

  def init(_stream_id, %{method: "GET", path: "/bench/plaintext"}, _opts) do
    {response("Hello, World!", "text/plain"), %{}}
  end

  def init(_stream_id, %{method: "POST", path: "/bench/json"}, _opts) do
    {[], %{json_body: true, chunks: []}}
  end

  def init(_stream_id, %{method: "GET", path: "/bench/query"} = request, _opts) do
    seed = :proplists.get_value("seed", :cowboy_req.parse_qs(request), "")
    {response(seed, "text/plain"), %{}}
  end

  def init(_stream_id, %{method: "GET", path: "/bench/path/" <> id}, _opts) do
    if id != "" and not String.contains?(id, "/") do
      {response(id, "text/plain"), %{}}
    else
      {response("", "text/plain", 404), %{}}
    end
  end

  def init(_stream_id, %{method: "GET", path: "/bench/cached/plaintext"}, _opts) do
    {response("Hello, World!", "text/plain"), %{}}
  end

  def init(_stream_id, %{method: "GET", path: "/bench/cached/query"} = request, _opts) do
    key = :proplists.get_value("key", :cowboy_req.parse_qs(request), "")
    case Map.fetch(@cached_queries, key) do
      {:ok, value} -> {response(value, "text/plain"), %{}}
      :error -> {response("", "text/plain", 404), %{}}
    end
  end

  def init(_stream_id, _request, _opts) do
    {response("", "text/plain", 404), %{}}
  end

  @impl :cowboy_stream
  def data(_stream_id, :fin, data, %{json_body: true, chunks: chunks}) do
    body = IO.iodata_to_binary([chunks, data])
    {response(body, "application/json"), %{}}
  end

  def data(_stream_id, :nofin, data, %{json_body: true} = state) do
    {[], %{state | chunks: [state.chunks, data]}}
  end

  def data(_stream_id, _is_fin, _data, state), do: {[], state}

  @impl :cowboy_stream
  def info(_stream_id, _info, state), do: {[], state}

  @impl :cowboy_stream
  def terminate(_stream_id, _reason, _state), do: :ok

  @impl :cowboy_stream
  def early_error(_stream_id, _reason, _partial_req, resp, _opts), do: resp

  defp response(body, content_type, status \\ 200) do
    [
      {:response, status,
       %{
         "content-length" => Integer.to_string(byte_size(body)),
         "content-type" => content_type
       }, body},
      :stop
    ]
  end
end
