mod payload;

use http::{HeaderValue, StatusCode};
use tako::extractors::json::Json;
use tako::responder::Responder;
use tako::router::Router;
use tako::types::Request;
use tako::{serve_per_thread, PerThreadConfig};

fn json(body: Vec<u8>) -> tako::types::Response {
    let mut r = (StatusCode::OK, String::from_utf8(body).unwrap_or_default()).into_response();
    r.headers_mut().insert("content-type", HeaderValue::from_static("application/json"));
    r
}

#[derive(serde::Deserialize)]
struct PostIn { name: String, values: Vec<i64> }

async fn post_json(Json(input): Json<PostIn>) -> impl Responder {
    let body = serde_json::to_vec(&serde_json::json!({
        "name": input.name,
        "values": input.values,
    })).unwrap_or_default();
    match payload::post(&body) {
        Some(v) => json(v),
        None => (StatusCode::BAD_REQUEST, String::new()).into_response(),
    }
}

fn main() -> std::io::Result<()> {
    let mut router = Router::new();
    router.get("/plaintext", || async { "Hello, World!" });
    router.get("/json", || async { json(payload::message()) });
    router.get("/query", |req: Request| async move { json(payload::query(req.uri().query().unwrap_or(""))) });
    // Replay the payload prepared before startup; cache the /query response bytes.
    router.get("/cached-plaintext", || async { payload::CACHED_PLAINTEXT_STR });
    router.get("/cached-query", |req: Request| async move { json(payload::cached_query(req.uri().query().unwrap_or(""))) });
    router.get("/route/{id}", |tako::extractors::path::Path(id): tako::extractors::path::Path<String>| async move {
        json(payload::route(&id))
    });
    router.post("/json", post_json);
    router.get("/headers", |req: Request| async move {
        let get = |k: &str| req.headers().get(k).and_then(|v| v.to_str().ok()).unwrap_or("").to_string();
        let id = get("x-bench-id");
        let mut r = json(payload::headers(&id, &get("x-bench-name")));
        if let Ok(v) = HeaderValue::from_str(&id) {
            r.headers_mut().insert("x-echo-id", v);
        }
        r
    });

    serve_per_thread(format!("0.0.0.0:{}", payload::port()).as_str(), router, PerThreadConfig::default())
}
