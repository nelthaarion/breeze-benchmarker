require "spectre"

CACHED_QUERIES = {
  "abcdefgh" => "abcdefgh",
  "ijklmnop" => "ijklmnop",
  "qrstuvwx" => "qrstuvwx",
}

app = Spectre.new

app.get("/") { |_req, res| res.send("") }
app.post("/user") { |_req, res| res.send("") }
app.get("/user/:id") { |req, res| res.send(req.params["id"]) }

app.get("/bench/plaintext") do |_req, res|
  res.type("text/plain").send("Hello, World!")
end

app.post("/bench/json") do |req, res|
  res.type("application/json").send(req.body.empty? ? "{}" : req.body)
end

app.get("/bench/query") do |req, res|
  res.type("text/plain").send(req.query["seed"]? || "")
end

app.get("/bench/path/:id") do |req, res|
  res.type("text/plain").send(req.params["id"])
end

app.get("/bench/cached/plaintext") do |_req, res|
  res.type("text/plain").send("Hello, World!")
end

app.get("/bench/cached/query") do |req, res|
  value = CACHED_QUERIES[req.query["key"]? || ""]?
  if value
    res.type("text/plain").send(value)
  else
    res.send_status(404)
  end
end

Fiber::ExecutionContext.default.resize(maximum: System.cpu_count)
app.listen 3000, "0.0.0.0", reuse_port: true
