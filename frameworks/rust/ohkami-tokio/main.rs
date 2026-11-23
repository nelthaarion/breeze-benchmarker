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

#[derive(Deserialize)]
struct L {
    n: Option<i64>,
    seed: Option<i64>,
}

#[derive(Serialize)]
struct Item {
    id: i64,
    name: String,
    value: i64,
    tags: [&'static str; 3],
}

#[tokio::main]
async fn main() {
    let port: u16 = std::env::var("PORT").ok().and_then(|p| p.parse().ok()).unwrap_or(8080);
    Ohkami::new((
        "/plaintext".GET(async || "Hello, World!"),
        "/json".GET(async || JSON(Msg { message: "Hello, World!" })),
        "/query".GET(async |Query(q): Query<Q>| JSON(q)),
        "/route/:id".GET(async |Path(id): Path<i64>| JSON(serde_json::json!({ "id": id }))),
        "/json".POST(async |JSON(b): JSON<PostIn>| {
            let sum = b.values.iter().sum();
            JSON(PostOut { name: b.name, count: b.values.len(), sum })
        }),
        "/headers".GET(async |req: &Request| {
            let get = |k: &str| req.headers.get(k).unwrap_or("").to_string();
            let id = get("X-Bench-Id");
            Response::OK().with_headers(|h| h.custom("X-Echo-Id", id.clone())).with_json(HeadersOut { id, name: get("X-Bench-Name") })
        }),
        "/large-json".GET(async |Query(l): Query<L>| {
            let mut n = l.n.unwrap_or(0);
            let seed = l.seed.unwrap_or(0);
            if !(0..=1_000_000).contains(&n) {
                n = 0;
            }
            JSON((0..n).map(|i| Item { id: i, name: format!("item-{}", i), value: seed + 2 * i, tags: ["a", "b", "c"] }).collect::<Vec<_>>())
        }),
    ))
    .howl(format!("0.0.0.0:{}", port))
    .await
}
