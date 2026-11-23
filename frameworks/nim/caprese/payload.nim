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

proc largeJson*(q: string): string =
  var n = 0
  var seed = 0
  try: n = parseInt(qparam(q, "n")) except ValueError: discard
  try: seed = parseInt(qparam(q, "seed")) except ValueError: discard
  if n < 0 or n > 1_000_000: n = 0
  result = newStringOfCap(n * 60)
  result.add '['
  for i in 0 ..< n:
    if i > 0: result.add ','
    result.add "{\"id\":" & $i & ",\"name\":\"item-" & $i & "\",\"value\":" & $(seed + 2 * i) & ",\"tags\":[\"a\",\"b\",\"c\"]}"
  result.add ']'
