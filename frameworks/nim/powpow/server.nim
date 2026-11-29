import pkg/powpow
import std/[cpuinfo, httpcore, net, strutils]
import payload

let server = newHttpServer(countProcessors())

proc handler(req: HttpRequest, res: HttpResponse) =
  {.gcsafe.}:
    let full = req.getPath()
    let qpos = full.find('?')
    let path = if qpos >= 0: full[0 ..< qpos] else: full
    let q = if qpos >= 0: full[qpos + 1 .. ^1] else: ""
    let m = req.getMethod()
    if m == HttpGet:
      case path
      of "/plaintext": res.header("Content-Type", "text/plain; charset=utf-8").status(Http200).send("Hello, World!")
      of "/json": res.header("Content-Type", "application/json").status(Http200).send(messageJson())
      of "/query": res.header("Content-Type", "application/json").status(Http200).send(queryJson(q))
      of "/cached-plaintext": res.header("Content-Type", "text/plain; charset=utf-8").status(Http200).send(cachedPlaintext)
      of "/cached-query": res.header("Content-Type", "application/json").status(Http200).send(cachedQueryJson(q))
      of "/headers":
        let id = req.getHeaderValue("x-bench-id")
        res.header("Content-Type", "application/json").header("X-Echo-Id", id).status(Http200).send(headersJson(id, req.getHeaderValue("x-bench-name")))
      else:
        if path.startsWith("/route/") and path.len > 7 and '/' notin path[7 .. ^1]:
          res.header("Content-Type", "application/json").status(Http200).send(routeJson(path[7 .. ^1]))
        else:
          res.sendError(Http404, "Not Found")
    elif m == HttpPost and path == "/json":
      var ok = false
      let r = postJson(req.getBodyString(), ok)
      if ok: res.header("Content-Type", "application/json").status(Http200).send(r)
      else: res.sendError(Http400, "Bad Request")
    else:
      res.sendError(Http404, "Not Found")

server.start(handler, "0.0.0.0", Port(portNumber()))
