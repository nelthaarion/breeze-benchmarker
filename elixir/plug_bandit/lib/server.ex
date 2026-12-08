defmodule Server do
  use Plug.Router

  @cached_queries %{
    "abcdefgh" => "abcdefgh",
    "ijklmnop" => "ijklmnop",
    "qrstuvwx" => "qrstuvwx"
  }

  plug :fetch_query_params
  plug :match
  plug :dispatch

  get "/" do
    send_resp(conn, 200, "")
  end

  get "/user/:id" do
    send_resp(conn, 200, id)
  end

  post "/user" do
    send_resp(conn, 200, "")
  end

  get "/bench/plaintext" do
    conn
    |> Plug.Conn.put_resp_content_type("text/plain")
    |> send_resp(200, "Hello, World!")
  end

  post "/bench/json" do
    case Plug.Conn.read_body(conn) do
      {:ok, body, conn} ->
        conn
        |> Plug.Conn.put_resp_content_type("application/json")
        |> send_resp(200, body)

      {:more, _body, conn} ->
        send_resp(conn, 400, "")
    end
  end

  get "/bench/query" do
    conn
    |> Plug.Conn.put_resp_content_type("text/plain")
    |> send_resp(200, Map.get(conn.query_params, "seed", ""))
  end

  get "/bench/path/:id" do
    conn
    |> Plug.Conn.put_resp_content_type("text/plain")
    |> send_resp(200, id)
  end

  get "/bench/cached/plaintext" do
    conn
    |> Plug.Conn.put_resp_content_type("text/plain")
    |> send_resp(200, "Hello, World!")
  end

  get "/bench/cached/query" do
    case Map.fetch(@cached_queries, Map.get(conn.query_params, "key", "")) do
      {:ok, value} ->
        conn
        |> Plug.Conn.put_resp_content_type("text/plain")
        |> send_resp(200, value)

      :error ->
        send_resp(conn, 404, "")
    end
  end

  defp read_full_body(conn, acc \\ []) do
    case Plug.Conn.read_body(conn) do
      {:ok, body, conn} ->
        {:ok, IO.iodata_to_binary([acc, body]), conn}

      {:more, body, conn} ->
        read_full_body(conn, [acc, body])
    end
  end

  match _ do
    send_resp(conn, 404, "")
  end
end
