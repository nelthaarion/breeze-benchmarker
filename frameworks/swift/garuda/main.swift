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

let port = ProcessInfo.processInfo.environment["PORT"] ?? "8080"

app.run(arguments: [
    CommandLine.arguments[0],
    "--host", "0.0.0.0",
    "--port", port,
    "--log-level", "error",
])
