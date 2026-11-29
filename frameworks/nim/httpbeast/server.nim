import options, asyncdispatch, strutils, httpbeast, net
import payload

const J = "Content-Type: application/json\c\L"

proc onRequest(req: Request): Future[void] =
  let full = req.path.get()
  let qpos = full.find('?')
  let path = if qpos >= 0: full[0 ..< qpos] else: full
  let q = if qpos >= 0: full[qpos + 1 .. ^1] else: ""
  let m = req.httpMethod.get()
  if m == HttpGet:
    case path
    of "/plaintext": req.send(Http200, "Hello, World!", "Content-Type: text/plain; charset=utf-8\c\L")
    of "/json": req.send(Http200, messageJson(), J)
    of "/query": req.send(Http200, queryJson(q), J)
    of "/cached-plaintext": req.send(Http200, cachedPlaintext, "Content-Type: text/plain; charset=utf-8\c\L")
    of "/cached-query": req.send(Http200, cachedQueryJson(q), J)
    of "/headers":
      var id, name: string
      if req.headers.isSome:
        id = req.headers.get().getOrDefault("x-bench-id")
        name = req.headers.get().getOrDefault("x-bench-name")
      req.send(Http200, headersJson(id, name), J & "X-Echo-Id: " & id & "\c\L")
    else:
      if path.startsWith("/route/") and path.len > 7 and '/' notin path[7 .. ^1]:
        req.send(Http200, routeJson(path[7 .. ^1]), J)
      elif path in ["/json", "/query", "/headers", "/plaintext", "/cached-plaintext", "/cached-query"]: req.send(Http405)
      else: req.send(Http404)
  elif m == HttpPost and path == "/json":
    var ok = false
    let r = postJson(req.body.get(""), ok)
    if ok: req.send(Http200, r, J) else: req.send(Http400)
  else:
    req.send(Http404)

run(onRequest, initSettings(port = Port(portNumber())))
