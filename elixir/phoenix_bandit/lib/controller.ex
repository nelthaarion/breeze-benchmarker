defmodule Server.Controller do
  use Phoenix.Controller, namespace: Server

  @cached_queries %{
    "abcdefgh" => "abcdefgh",
    "ijklmnop" => "ijklmnop",
    "qrstuvwx" => "qrstuvwx"
  }

  def index(conn, _params), do: Plug.Conn.send_resp(conn, 200, "")
  def show(conn, %{"id" => id}), do: Plug.Conn.send_resp(conn, 200, id)
  def create(conn, _params), do: Plug.Conn.send_resp(conn, 200, "")

  def plaintext(conn, _params) do
    conn
    |> Plug.Conn.put_resp_content_type("text/plain")
    |> Plug.Conn.send_resp(200, "Hello, World!")
  end

  def json(conn, _params) do
    case read_full_body(conn) do
      {:ok, body, conn} ->
        conn
        |> Plug.Conn.put_resp_content_type("application/json")
        |> Plug.Conn.send_resp(200, body)
    end
  end

  def query(conn, %{"seed" => seed}) do
    conn
    |> Plug.Conn.put_resp_content_type("text/plain")
    |> Plug.Conn.send_resp(200, seed)
  end

  def query(conn, _params) do
    conn
    |> Plug.Conn.put_resp_content_type("text/plain")
    |> Plug.Conn.send_resp(200, "")
  end

  def path(conn, %{"id" => id}) do
    conn
    |> Plug.Conn.put_resp_content_type("text/plain")
    |> Plug.Conn.send_resp(200, id)
  end

  def cached_plaintext(conn, _params), do: plaintext(conn, %{})

  def cached_query(conn, %{"key" => key}) do
    case Map.fetch(@cached_queries, key) do
      {:ok, value} ->
        conn
        |> Plug.Conn.put_resp_content_type("text/plain")
        |> Plug.Conn.send_resp(200, value)

      :error ->
        Plug.Conn.send_resp(conn, 404, "")
    end
  end

  def cached_query(conn, _params), do: Plug.Conn.send_resp(conn, 404, "")
  defp read_full_body(conn, acc \\ []) do
    case Plug.Conn.read_body(conn) do
      {:ok, body, conn} ->
        {:ok, IO.iodata_to_binary([acc, body]), conn}

      {:more, body, conn} ->
        read_full_body(conn, [acc, body])
    end
  end
end
