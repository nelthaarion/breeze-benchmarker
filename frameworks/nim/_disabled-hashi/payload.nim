import std/[json, strutils, uri, os, parseutils, tables, hashes]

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

# --- cached routes ---

# The complete plaintext payload, prepared before the server starts (a constant
# in the binary); the /cached-plaintext handler only replays it.
const cachedPlaintext* = "Hello, World!"

# The key covers every input the /cached-query response depends on: the exact
# name and the parsed age, the same two parameters queryJson reads.
type
  QueryKey* = object
    name*: string
    age*: int64

proc hash*(x: QueryKey): Hash =
  ## Both fields participate: an incomplete key would serve wrong answers.
  result = x.name.hash !& x.age.hash
  result = !$result

# A bounded, per-thread cache of complete serialized JSON responses: each of
# the server's event-loop threads (one per CPU) keeps its own store, mirroring
# how Anole's native response cache keeps one per executor, so there is no lock
# and no cross-thread sharing. One arbitrary entry is evicted when the capacity
# is reached, which bounds memory; the benchmark's ~256-key working set never
# reaches it.
var
  queryCache* {.threadvar.}: Table[QueryKey, string]
  queryCacheReady* {.threadvar.}: bool

const queryCacheCap* = 8192

proc cachedQueryJson*(q: string): string {.gcsafe.} =
  ## The /cached-query response: the cached serialized JSON for (name, age),
  ## built on a miss exactly like queryJson builds it.
  if not queryCacheReady:
    queryCache = initTable[QueryKey, string]()
    queryCacheReady = true
  var age = 0'i64
  try: age = parseInt(qparam(q, "age")).int64 except ValueError: discard
  let key = QueryKey(name: qparam(q, "name"), age: age)
  if queryCache.hasKey(key):
    return queryCache[key]
  let body = queryJson(q)
  if queryCache.len >= queryCacheCap:
    # bound the cache: drop one arbitrary entry
    for k in keys(queryCache):
      queryCache.del(k)
      break
  queryCache[key] = body
  return body
