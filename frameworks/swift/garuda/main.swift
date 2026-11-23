import Foundation
import Garuda

let app = Application()

func json(_ response: Response, _ object: Any) {
    let data = (try? JSONSerialization.data(withJSONObject: object)) ?? Data("{}".utf8)
    response.setHeader("Content-Type", "application/json")
    response.send(data)
}

app.get("/plaintext") { _, response in
    response.setHeader("Content-Type", "text/plain; charset=utf-8")
    response.send("Hello, World!")
}

app.get("/json") { _, response in
    json(response, ["message": "Hello, World!"])
}

app.get("/query") { request, response in
    json(response, ["name": request.query("name") ?? "", "age": Int(request.query("age") ?? "") ?? 0])
}

app.get("/route/:id") { request, response in
    request.withParameter(0) { json(response, ["id": Int($0) ?? 0]) }
}

app.post("/json") { request, response in
    guard let object = try? JSONSerialization.jsonObject(with: request.body) as? [String: Any],
          let values = object["values"] as? [Int] else {
        response.send(status: 400)
        return
    }
    json(response, ["name": object["name"] ?? "", "count": values.count, "sum": values.reduce(0, +)])
}

app.get("/headers") { request, response in
    let id = request.header("X-Bench-Id") ?? ""
    response.setHeader("X-Echo-Id", id)
    json(response, ["id": id, "name": request.header("X-Bench-Name") ?? ""])
}

app.get("/large-json") { request, response in
    var n = Int(request.query("n") ?? "") ?? 0
    let seed = Int(request.query("seed") ?? "") ?? 0
    if n < 0 || n > 1_000_000 { n = 0 }
    var out = "["
    out.reserveCapacity(n * 64)
    for i in 0..<n {
        if i > 0 { out += "," }
        out += "{\"id\":\(i),\"name\":\"item-\(i)\",\"value\":\(seed + 2 * i),\"tags\":[\"a\",\"b\",\"c\"]}"
    }
    out += "]"
    response.setHeader("Content-Type", "application/json")
    response.send(out)
}

app.run(arguments: [
    CommandLine.arguments[0],
    "--host", "0.0.0.0",
    "--port", getenv("PORT").flatMap { String(validatingCString: $0) } ?? "8080",
    "--log-level", "error",
])
