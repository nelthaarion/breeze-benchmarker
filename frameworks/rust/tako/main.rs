mod payload;

use http::{HeaderValue, StatusCode};
use tako::responder::Responder;
use tako::router::Router;
use tako::types::Request;
use tako::{serve_per_thread, PerThreadConfig};

fn json(body: Vec<u8>) -> tako::types::Response {
    let mut r = (StatusCode::OK, String::from_utf8(body).unwrap_or_default()).into_response();
    r.headers_mut().insert("content-type", HeaderValue::from_static("application/json"));
    r
}

fn main() -> std::io::Result<()> {
    let mut router = Router::new();
    router.get("/plaintext", || async { "Hello, World!" });
    router.get("/json", || async { json(payload::message()) });
    router.get("/query", |req: Request| async move { json(payload::query(req.uri().query().unwrap_or(""))) });
    router.get("/route/{id}", |tako::extractors::path::Path(id): tako::extractors::path::Path<String>| async move {
        json(payload::route(&id))
    });
    router.post("/json", |tako::extractors::bytes::Bytes(b): tako::extractors::bytes::Bytes| async move {
        match payload::post(&b) {
            Some(v) => json(v),
            None => (StatusCode::BAD_REQUEST, String::new()).into_response(),
        }
    });
    router.get("/headers", |req: Request| async move {
        let get = |k: &str| req.headers().get(k).and_then(|v| v.to_str().ok()).unwrap_or("").to_string();
        let id = get("x-bench-id");
        let mut r = json(payload::headers(&id, &get("x-bench-name")));
        if let Ok(v) = HeaderValue::from_str(&id) {
            r.headers_mut().insert("x-echo-id", v);
        }
        r
    });
    router.get("/large-json", |req: Request| async move { json(payload::large(req.uri().query().unwrap_or(""))) });

    serve_per_thread(format!("0.0.0.0:{}", payload::port()).as_str(), router, PerThreadConfig::default())
}
