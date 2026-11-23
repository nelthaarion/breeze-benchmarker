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

async fn plaintext() -> HttpResponse {
    HttpResponse::Ok().content_type("text/plain; charset=utf-8").body("Hello, World!")
}

async fn json() -> web::Json<Msg> {
    web::Json(Msg { message: "Hello, World!" })
}

async fn query(q: web::Query<Q>) -> web::Json<Q> {
    web::Json(q.into_inner())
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

async fn large(q: web::Query<L>) -> web::Json<Vec<Item>> {
    let mut n = q.n.unwrap_or(0);
    let seed = q.seed.unwrap_or(0);
    if !(0..=1_000_000).contains(&n) {
        n = 0;
    }
    web::Json((0..n).map(|i| Item { id: i, name: format!("item-{}", i), value: seed + 2 * i, tags: ["a", "b", "c"] }).collect())
}

#[actix_web::main]
async fn main() -> std::io::Result<()> {
    let port: u16 = std::env::var("PORT").ok().and_then(|p| p.parse().ok()).unwrap_or(8080);
    HttpServer::new(|| {
        App::new()
            .route("/plaintext", web::get().to(plaintext))
            .route("/json", web::get().to(json))
            .route("/query", web::get().to(query))
            .route("/route/{id}", web::get().to(route))
            .route("/json", web::post().to(post_json))
            .route("/headers", web::get().to(headers))
            .route("/large-json", web::get().to(large))
    })
    .bind(("0.0.0.0", port))?
    .run()
    .await
}
