import caprese
import payload
# Avoid importing strutils.count into Caprese's dirty DSL templates.
from std/strutils import find, replace

proc addEchoIdHeader(response, value: string): string =
  ## Preserve Caprese's generated headers and insert the benchmark echo header.
  ## Caprese's addHeader API sets status/content-type; it has no custom-header overload.
  let separator = response.find("\c\L\c\L")
  if separator < 0:
    return response
  let safeValue = value.replace("\r", "").replace("\n", "")
  result = response[0 ..< separator] & "\c\LX-Echo-Id: " & safeValue & response[separator .. ^1]

config:
  sslLib = None
  headerServer = true
  headerDate = true
  headerContentType = true
  activeHeader = true
  connectionPreferred = InternalConnection
  postRequestMethod = true
  # Caprese generates typed identifiers for custom request headers.
  # reqHeader() expects one of these identifiers, not a raw string.
  httpHeader:
    HeaderBenchId: "X-Bench-Id"
    HeaderBenchName: "X-Bench-Name"

# Caprese uses the port as a compile-time literal in its routes macro.
server("0.0.0.0", 8080):
  routes:
    get "/plaintext": "Hello, World!".addHeader(Status200, RawMimeType("text/plain; charset=utf-8")).send
    get "/json": messageJson().addHeader(Status200, RawMimeType("application/json")).send
    get "/query":
      queryJson("").addHeader(Status200, RawMimeType("application/json")).send
    # The Caprese matcher compares the full request target, not only the path.
    get "/query?:rawQuery":
      queryJson(rawQuery).addHeader(Status200, RawMimeType("application/json")).send
    get "/route/:id": routeJson(id).addHeader(Status200, RawMimeType("application/json")).send
    get "/headers":
      let hid = reqHeader(HeaderBenchId)
      let body = headersJson(hid, reqHeader(HeaderBenchName))
      let response = body.addHeader(Status200, RawMimeType("application/json")).addEchoIdHeader(hid)
      send(response)
    post "/json":
      # The POST DSL injects the decoded request body as `content`.
      var ok = false
      let r = postJson(content, ok)
      if ok: r.addHeader(Status200, RawMimeType("application/json")).send else: "Bad Request".addHeader(Status400, RawMimeType("text/plain")).send
    get "/cached-plaintext": cachedPlaintext.addHeader(Status200, RawMimeType("text/plain; charset=utf-8")).send
    get "/cached-query":
      cachedQueryJson("").addHeader(Status200, RawMimeType("application/json")).send
    # The Caprese matcher compares the full request target, not only the path.
    get "/cached-query?:rawQuery":
      cachedQueryJson(rawQuery).addHeader(Status200, RawMimeType("application/json")).send

serverStart()
