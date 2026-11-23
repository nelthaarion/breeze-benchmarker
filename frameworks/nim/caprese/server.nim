import caprese
import payload

config:
  sslLib = None
  headerServer = true
  headerDate = true
  headerContentType = true
  activeHeader = true
  connectionPreferred = InternalConnection
  postRequestMethod = true

server(ip = "0.0.0.0", port = portNumber()):
  routes:
    get "/plaintext": "Hello, World!".addHeader("text").send
    get "/json": messageJson().addHeader("json").send
    get "/query": queryJson(urlQuery).addHeader("json").send
    get "/route/:id": routeJson(id).addHeader("json").send
    get "/headers":
      let hid = reqHeader("x-bench-id")
      headersJson(hid, reqHeader("x-bench-name")).addHeader("json", "X-Echo-Id: " & hid).send
    get "/large-json": largeJson(urlQuery).addHeader("json").send
    post "/json":
      var ok = false
      let r = postJson(reqBody, ok)
      if ok: r.addHeader("json").send else: "".addHeader("text").send

serverStart()
