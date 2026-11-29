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

// --- cached routes ---

// The complete plaintext payload, prepared before the server starts (a static
// in the binary) and kept in memory; the /cached-plaintext handler only replays it.
const CACHED_PLAINTEXT: &str = "Hello, World!";

// The key covers every input the /cached-query response depends on: the exact
// name and the parsed age, the same two parameters /query reads.
#[derive(PartialEq, Eq, Hash, Clone)]
struct QueryKey {
    name: String,
    age: i64,
}

struct CacheInner {
    m: std::collections::HashMap<QueryKey, Vec<u8>>,
}

static QUERY_CACHE: std::sync::OnceLock<std::sync::Mutex<CacheInner>> = std::sync::OnceLock::new();
const CACHE_CAP: usize = 8192;

// The cached-query response body: the cached serialized JSON for (name, age),
// built on a miss exactly like /query builds it (Json(q) serializes with
// serde_json).
fn cached_query_body(q: &Q) -> Vec<u8> {
    let key = QueryKey { name: q.name.clone(), age: q.age };
    let cache = QUERY_CACHE.get_or_init(|| std::sync::Mutex::new(CacheInner { m: std::collections::HashMap::new() }));
    if let Some(body) = cache.lock().unwrap().m.get(&key).cloned() {
        return body;
    }
    let body = serde_json::to_vec(q).unwrap();
    let mut g = cache.lock().unwrap();
    if g.m.len() >= CACHE_CAP {
        // bound the cache: drop one arbitrary entry
        if let Some(old) = g.m.keys().next().cloned() { g.m.remove(&old); }
    }
    g.m.insert(key, body.clone());
    body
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
        // Replay the payload prepared before startup; cache the /query response bytes.
        // with_payload is ohkami's raw-bytes reply: the cached JSON verbatim with the
        // same application/json content type Json(q) would set.
        "/cached-plaintext".GET(async || CACHED_PLAINTEXT),
        "/cached-query".GET(async |Query(q): Query<Q>| {
            Response::OK().with_payload("application/json", cached_query_body(&q))
        }),
    ))
    .howl(format!("0.0.0.0:{}", port))
    .await
}
