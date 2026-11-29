import Foundation
import Garuda

struct QueryInput: Decodable {
    let name: String?
    let age: Int?
}

struct RouteOutput: Encodable { let id: Int }
struct QueryOutput: Encodable { let name: String; let age: Int }
struct PostInput: Decodable { let name: String; let values: [Int] }
struct PostOutput: Encodable { let name: String; let count: Int; let sum: Int }
struct HeaderOutput: Encodable { let id: String; let name: String }

// --- cached routes ---

// The complete plaintext payload, prepared before the server starts (a
// constant); the /cached-plaintext handler only replays it.
let cachedPlaintext = "Hello, World!"

// The key covers every input the /cached-query response depends on: the exact
// name and the parsed age, the same two parameters /query reads. A struct key
// with Hashable-conforming fields hashes both.
struct QueryKey: Hashable {
    let name: String
    let age: Int
}

// A bounded, thread-safe cache of complete serialized JSON responses (the
// server may dispatch handlers on several threads), guarded by a lock. One
// arbitrary entry is evicted when the capacity is reached, which bounds
// memory; the benchmark's ~256-key working set never reaches it.
final class QueryCache {
    private var map: [QueryKey: [UInt8]] = [:]
    private let lock = NSLock()
    private let capacity: Int

    init(capacity: Int = 8192) {
        self.capacity = capacity
    }

    func get(_ key: QueryKey) -> [UInt8]? {
        lock.lock()
        defer { lock.unlock() }
        return map[key]
    }

    func put(_ key: QueryKey, _ body: [UInt8]) {
        lock.lock()
        defer { lock.unlock() }
        if map.count >= capacity {
            // bound the cache: drop one arbitrary entry
            if let k = map.keys.first {
                map.removeValue(forKey: k)
            }
        }
        map[key] = body
    }
}

let queryCache = QueryCache()

// The /cached-query response: the cached serialized JSON for (name, age),
// built on a miss exactly like /query builds it (JSON(QueryOutput) encodes with
// the same JSONEncoder settings).
func cachedQueryBody(name: String, age: Int) -> [UInt8] {
    let key = QueryKey(name: name, age: age)
    if let hit = queryCache.get(key) {
        return hit
    }
    let body = Array((try? JSONEncoder().encode(QueryOutput(name: name, age: age))) ?? Data("{}".utf8))
    queryCache.put(key, body)
    return body
}

let app = Application()

app.get("/plaintext") {
    Text("Hello, World!")
}

app.get("/json") {
    JSON(["message": "Hello, World!"])
}

app.get("/query") { (query: Query<QueryInput>) in
    JSON(QueryOutput(name: query.value.name ?? "", age: query.value.age ?? 0))
}

app.get("/route/:id") { (id: Path<Int>) in
    JSON(RouteOutput(id: id.value))
}

app.post("/json") { (body: Body<PostInput>) in
    let input = body.value
    return JSON(PostOutput(name: input.name, count: input.values.count, sum: input.values.reduce(0, +)))
}

app.get("/headers") { request, response in
    let id = request.header("X-Bench-Id") ?? ""
    let name = request.header("X-Bench-Name") ?? ""
    response.addHeader("X-Echo-Id", id)
    response.send(bytes: Array((try? JSONEncoder().encode(HeaderOutput(id: id, name: name))) ?? Data("{}".utf8)), contentType: "application/json")
}

app.get("/cached-plaintext") {
    Text(cachedPlaintext)
}

app.get("/cached-query") { (query: Query<QueryInput>) in
    // Hit or miss, the response body is the cached serialized JSON; on a miss
    // it is built exactly like /query builds it (QueryOutput via JSONEncoder).
    Bytes(cachedQueryBody(name: query.value.name ?? "", age: query.value.age ?? 0), contentType: "application/json")
}

let port = ProcessInfo.processInfo.environment["PORT"] ?? "8080"

app.run(arguments: [
    CommandLine.arguments[0],
    "--host", "0.0.0.0",
    "--port", port,
    "--log-level", "error",
])
