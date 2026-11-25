import std/[json, strutils, uri, os, parseutils]

proc qparam*(q, key: string): string =
  for (k, v) in decodeQuery(q):
    if k == key: return v
  ""

proc portNumber*(): int =
  let p = getEnv("PORT")
  if p.len > 0: parseInt(p) else: 8080

proc messageJson*(): string = $(%*{"message": "Hello, World!"})

proc queryJson*(q: string): string =
  var age = 0
  try: age = parseInt(qparam(q, "age")) except ValueError: discard
  $(%*{"name": qparam(q, "name"), "age": age})

proc routeJson*(id: string): string =
  var n = 0
  try: n = parseInt(id) except ValueError: discard
  $(%*{"id": n})

proc postJson*(body: string, ok: var bool): string =
  ok = false
  try:
    let j = parseJson(body)
    var sum = 0
    for v in j["values"]: sum += v.getInt()
    ok = true
    return $(%*{"name": j["name"].getStr(), "count": j["values"].len, "sum": sum})
  except CatchableError:
    discard

proc headersJson*(id, name: string): string = $(%*{"id": id, "name": name})
