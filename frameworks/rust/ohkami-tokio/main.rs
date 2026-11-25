use ohkami::prelude::*;
use ohkami::serde::{Deserialize, Serialize};

#[derive(Serialize)]
struct Msg {
    message: &'static str,
}

#[derive(Deserialize, Serialize)]
struct Q {
    name: String,
    age: i64,
}

#[derive(Deserialize)]
struct PostIn {
    name: String,
    values: Vec<i64>,
}

#[derive(Serialize)]
struct PostOut {
    name: String,
    count: usize,
    sum: i64,
}

#[derive(Serialize)]
struct HeadersOut {
    id: String,
    name: String,
}

#[tokio::main]
async fn main() {
    let port: u16 = std::env::var("PORT").ok().and_then(|p| p.parse().ok()).unwrap_or(8080);
    Ohkami::new((
        "/plaintext".GET(async || "Hello, World!"),
        "/json".GET(async || Json(Msg { message: "Hello, World!" })),
        "/query".GET(async |Query(q): Query<Q>| Json(q)),
        "/route/:id".GET(async |Path(id): Path<i64>| Json(serde_json::json!({ "id": id }))),
        "/json".POST(async |Json(b): Json<PostIn>| {
            let sum = b.values.iter().sum();
            Json(PostOut { name: b.name, count: b.values.len(), sum })
        }),
        "/headers".GET(async |req: &Request| {
            let get = |k: &str| req.headers.get(k).unwrap_or("").to_string();
            let id = get("X-Bench-Id");
            Response::OK().with_headers(|h| h.x("X-Echo-Id", id.clone())).with_json(HeadersOut { id, name: get("X-Bench-Name") })
        }),
    ))
    .howl(format!("0.0.0.0:{}", port))
    .await
}
