import hashi
import payload

setLogLevel(error)

proc jsonResp(body: string): Response =
  result = newResponse(200, body)
  result.setHeader("Content-Type", "application/json")

proc plaintext(req: Request): Response {.nimcall, raises.} =
  result = newResponse(200, "Hello, World!")
  result.setHeader("Content-Type", "text/plain; charset=utf-8")

proc message(req: Request): Response {.nimcall, raises.} = jsonResp(messageJson())
proc query(req: Request): Response {.nimcall, raises.} = jsonResp(queryJson(req.queryString()))
proc route(req: Request): Response {.nimcall, raises.} = jsonResp(routeJson(pathParam(req, "id")))
proc postJsonH(req: Request): Response {.nimcall, raises.} =
  var ok = false
  let r = postJson(req.body(), ok)
  if ok: jsonResp(r) else: newResponse(400, "")
proc headers(req: Request): Response {.nimcall, raises.} =
  let id = req.header("x-bench-id")
  result = jsonResp(headersJson(id, req.header("x-bench-name")))
  result.setHeader("X-Echo-Id", id)
proc cachedPlaintextRoute(req: Request): Response {.nimcall, raises.} =
  result = newResponse(200, cachedPlaintext)
  result.setHeader("Content-Type", "text/plain; charset=utf-8")

proc cachedQueryRoute(req: Request): Response {.nimcall, raises.} =
  jsonResp(cachedQueryJson(req.queryString()))

get("/plaintext", plaintext)
get("/json", message)
get("/query", query)
get("/route/:id", route)
post("/json", postJsonH)
get("/headers", headers)
get("/cached-plaintext", cachedPlaintextRoute)
get("/cached-query", cachedQueryRoute)

serve(portNumber().uint16, bindAddr = "0.0.0.0")
