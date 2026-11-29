use serde::{Deserialize, Serialize};
use warp::Filter;
use warp::Reply;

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
// built on a miss exactly like /query builds it (warp::reply::json serializes
// with serde_json). The critical section is tiny, so a std Mutex is fine.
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

// A raw-bytes JSON reply: the same body and single content-type header warp's
// own Json reply produces, without re-serializing.
struct CachedJson(Vec<u8>);

impl warp::reply::Reply for CachedJson {
    fn into_response(self) -> warp::reply::Response {
        let mut res = warp::http::Response::new(self.0);
        res.headers_mut().insert(warp::http::header::CONTENT_TYPE, warp::http::HeaderValue::from_static("application/json"));
        // warp's blanket `Reply for http::Response<T>` maps the Vec<u8> body
        // into its own body type.
        res.into_response()
    }
}

#[tokio::main]
async fn main() {
    let port: u16 = std::env::var("PORT").ok().and_then(|p| p.parse().ok()).unwrap_or(8080);

    let plaintext = warp::path!("plaintext").and(warp::get()).map(|| {
        warp::reply::with_header("Hello, World!", "content-type", "text/plain; charset=utf-8").into_response()
    });
    let json = warp::path!("json")
        .and(warp::get())
        .map(|| warp::reply::json(&serde_json::json!({ "message": "Hello, World!" })).into_response());
    let query = warp::path!("query")
        .and(warp::get())
        .and(warp::query::<Q>())
        .map(|q: Q| warp::reply::json(&q).into_response());
    // Replay the payload prepared before startup; cache the /query response bytes.
    let cached_plaintext = warp::path!("cached-plaintext").and(warp::get()).map(|| {
        warp::reply::with_header(CACHED_PLAINTEXT, "content-type", "text/plain; charset=utf-8").into_response()
    });
    let cached_query = warp::path!("cached-query")
        .and(warp::get())
        .and(warp::query::<Q>())
        .map(|q: Q| CachedJson(cached_query_body(&q)).into_response());
    let route = warp::path!("route" / i64)
        .and(warp::get())
        .map(|id: i64| warp::reply::json(&serde_json::json!({ "id": id })).into_response());
    let post = warp::path!("json")
        .and(warp::post())
        .and(warp::body::json::<PostIn>())
        .map(|b: PostIn| {
            let sum: i64 = b.values.iter().sum();
            warp::reply::json(&serde_json::json!({ "name": b.name, "count": b.values.len(), "sum": sum })).into_response()
        });
    let headers = warp::path!("headers")
        .and(warp::get())
        .and(warp::header::optional::<String>("x-bench-id"))
        .and(warp::header::optional::<String>("x-bench-name"))
        .map(|id: Option<String>, name: Option<String>| {
            let id = id.unwrap_or_default();
            let body = warp::reply::json(&serde_json::json!({ "id": id, "name": name.unwrap_or_default() }));
            warp::reply::with_header(body, "x-echo-id", id).into_response()
        });
    let routes = plaintext.or(json).unify().or(query).unify().or(cached_plaintext).unify().or(cached_query).unify().or(route).unify().or(post).unify().or(headers).unify();
    warp::serve(routes).run(([0, 0, 0, 0], port)).await;
}
