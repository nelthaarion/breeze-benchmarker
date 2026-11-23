use argan::{
    data::json::Json,
    handler::HandlerSetter,
    http::{HeaderValue, Method},
    request::RequestHead,
    response::{IntoResponse, Response},
    Resource, Server,
};
use hyper_util::{rt::TokioExecutor, server::conn::auto::Builder};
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

async fn plaintext() -> &'static str {
    "Hello, World!"
}

async fn message() -> Json<Msg> {
    Json(Msg { message: "Hello, World!" })
}

async fn query(head: RequestHead) -> Json<Q> {
    Json(head.query_params_as::<Q>().unwrap_or(Q { name: String::new(), age: 0 }))
}

async fn route(head: RequestHead) -> Json<serde_json::Value> {
    let id: i64 = head.path_params_as::<i64>().unwrap_or(0);
    Json(serde_json::json!({ "id": id }))
}

async fn post_json(Json(b): Json<PostIn>) -> Json<serde_json::Value> {
    let sum: i64 = b.values.iter().sum();
    Json(serde_json::json!({ "name": b.name, "count": b.values.len(), "sum": sum }))
}

async fn headers(head: RequestHead) -> Response {
    let get = |k: &str| head.headers_ref().get(k).and_then(|v| v.to_str().ok()).unwrap_or("").to_string();
    let id = get("x-bench-id");
    let mut r = Json(serde_json::json!({ "id": id, "name": get("x-bench-name") })).into_response();
    if let Ok(v) = HeaderValue::from_str(&id) {
        r.headers_mut().insert("x-echo-id", v);
    }
    r
}

async fn large(head: RequestHead) -> Json<Vec<Item>> {
    let l = head.query_params_as::<L>().unwrap_or(L { n: None, seed: None });
    let mut n = l.n.unwrap_or(0);
    let seed = l.seed.unwrap_or(0);
    if !(0..=1_000_000).contains(&n) {
        n = 0;
    }
    Json((0..n).map(|i| Item { id: i, name: format!("item-{}", i), value: seed + 2 * i, tags: ["a", "b", "c"] }).collect())
}

#[tokio::main]
async fn main() {
    let port: u16 = std::env::var("PORT").ok().and_then(|p| p.parse().ok()).unwrap_or(8080);
    let mut root = Resource::new("/");

    root.subresource_mut("/plaintext").set_handler_for(Method::GET.to(plaintext));
    let json = root.subresource_mut("/json");
    json.set_handler_for(Method::GET.to(message));
    json.set_handler_for(Method::POST.to(post_json));
    root.subresource_mut("/query").set_handler_for(Method::GET.to(query));
    root.subresource_mut("/route/{id}").set_handler_for(Method::GET.to(route));
    root.subresource_mut("/headers").set_handler_for(Method::GET.to(headers));
    root.subresource_mut("/large-json").set_handler_for(Method::GET.to(large));

    let service = root.into_arc_service();
    Server::new(Builder::new(TokioExecutor::new()))
        .serve(service, format!("0.0.0.0:{}", port).as_str())
        .await
        .unwrap();
}
