mod payload;

use http::{HeaderMap, Response, StatusCode, Uri};
use micro_web::date::DateServiceDecorator;
use micro_web::extract::Json;
use micro_web::responder::Responder;
use micro_web::router::{get, post, Router};
use micro_web::{responder, PathParams, Server};

fn reply(status: StatusCode, content_type: &str, body: Vec<u8>) -> Response<String> {
    Response::builder()
        .status(status)
        .header("content-type", content_type)
        .body(String::from_utf8(body).unwrap_or_default())
        .unwrap()
}

fn json(body: Vec<u8>) -> Response<String> {
    reply(StatusCode::OK, "application/json", body)
}

async fn plaintext() -> Response<String> {
    reply(StatusCode::OK, "text/plain; charset=utf-8", b"Hello, World!".to_vec())
}

async fn message() -> Response<String> {
    json(payload::message())
}

async fn query(uri: &Uri) -> Response<String> {
    json(payload::query(uri.query().unwrap_or("")))
}

async fn route<'s, 'r>(params: &PathParams<'s, 'r>) -> Response<String> {
    json(payload::route(params.get("id").unwrap_or("0")))
}

async fn post_json(Json(v): Json<serde_json::Value>) -> Response<String> {
    match payload::post(&serde_json::to_vec(&v).unwrap_or_default()) {
        Some(b) => json(b),
        None => reply(StatusCode::BAD_REQUEST, "text/plain", Vec::new()),
    }
}

async fn headers(h: &HeaderMap) -> Response<String> {
    let get = |k: &str| h.get(k).and_then(|v| v.to_str().ok()).unwrap_or("").to_string();
    let id = get("x-bench-id");
    let mut r = json(payload::headers(&id, &get("x-bench-name")));
    if let Ok(v) = http::HeaderValue::from_str(&id) {
        r.headers_mut().insert("x-echo-id", v);
    }
    r
}

async fn large(uri: &Uri) -> Response<String> {
    json(payload::large(uri.query().unwrap_or("")))
}

async fn default_handler() -> impl Responder {
    responder::NotFound
}

#[tokio::main]
async fn main() {
    let router = Router::builder()
        .route("/plaintext", get(plaintext))
        .route("/json", get(message))
        .route("/query", get(query))
        .route("/route/{id}", get(route))
        .route("/json", post(post_json))
        .route("/headers", get(headers))
        .route("/large-json", get(large))
        .with_global_decorator(DateServiceDecorator)
        .build();

    Server::builder()
        .router(router)
        .bind(format!("0.0.0.0:{}", payload::port()).as_str())
        .default_handler(default_handler)
        .build()
        .unwrap()
        .start()
        .await;
}
