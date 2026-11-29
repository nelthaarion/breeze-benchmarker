use actix_web::{web, App, HttpRequest, HttpResponse, HttpServer};
use serde::{Deserialize, Serialize};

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
struct Headers {
    id: String,
    name: String,
}

async fn plaintext() -> HttpResponse {
    HttpResponse::Ok().content_type("text/plain; charset=utf-8").body("Hello, World!")
}

async fn json() -> web::Json<Msg> {
    web::Json(Msg { message: "Hello, World!" })
}

async fn query(q: web::Query<Q>) -> web::Json<Q> {
    web::Json(q.into_inner())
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

// A bounded, thread-safe cache of complete serialized JSON responses (actix
// runs one worker per CPU). One arbitrary entry is evicted when the capacity
// is reached; the benchmark's ~256-key working set never reaches it.
struct CacheInner {
    m: std::collections::HashMap<QueryKey, Vec<u8>>,
}

static QUERY_CACHE: std::sync::OnceLock<std::sync::Mutex<CacheInner>> = std::sync::OnceLock::new();
const CACHE_CAP: usize = 8192;

async fn cached_plaintext() -> &'static str {
    CACHED_PLAINTEXT
}

async fn cached_query(q: web::Query<Q>) -> HttpResponse {
    let key = QueryKey { name: q.name.clone(), age: q.age };
    let cache = QUERY_CACHE.get_or_init(|| std::sync::Mutex::new(CacheInner { m: std::collections::HashMap::new() }));
    if let Some(body) = cache.lock().unwrap().m.get(&key).cloned() {
        return HttpResponse::Ok().content_type("application/json").body(body);
    }
    // Miss: serialize exactly like web::Json<Q> does (serde_json), keep it, replay it.
    let body = serde_json::to_vec(&q.into_inner()).unwrap();
    {
        let mut g = cache.lock().unwrap();
        if g.m.len() >= CACHE_CAP {
            if let Some(old) = g.m.keys().next().cloned() { g.m.remove(&old); }
        }
        g.m.insert(key, body.clone());
    }
    HttpResponse::Ok().content_type("application/json").body(body)
}

async fn route(id: web::Path<i64>) -> HttpResponse {
    HttpResponse::Ok().json(serde_json::json!({ "id": id.into_inner() }))
}

async fn post_json(body: web::Json<PostIn>) -> web::Json<PostOut> {
    let b = body.into_inner();
    let sum = b.values.iter().sum();
    web::Json(PostOut { name: b.name, count: b.values.len(), sum })
}

async fn headers(req: HttpRequest) -> HttpResponse {
    let get = |k: &str| req.headers().get(k).and_then(|v| v.to_str().ok()).unwrap_or("").to_string();
    let id = get("x-bench-id");
    HttpResponse::Ok().insert_header(("X-Echo-Id", id.clone())).json(Headers { id, name: get("x-bench-name") })
}


#[actix_web::main]
async fn main() -> std::io::Result<()> {
    let port: u16 = std::env::var("PORT").ok().and_then(|p| p.parse().ok()).unwrap_or(8080);
    HttpServer::new(|| {
        App::new()
            .route("/plaintext", web::get().to(plaintext))
            .route("/json", web::get().to(json))
            .route("/query", web::get().to(query))
            .route("/cached-plaintext", web::get().to(cached_plaintext))
            .route("/cached-query", web::get().to(cached_query))
            .route("/route/{id}", web::get().to(route))
            .route("/json", web::post().to(post_json))
            .route("/headers", web::get().to(headers))
    })
    .bind(("0.0.0.0", port))?
    .run()
    .await
}
