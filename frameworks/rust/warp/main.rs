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
    let routes = plaintext.or(json).unify().or(query).unify().or(route).unify().or(post).unify().or(headers).unify();
    warp::serve(routes).run(([0, 0, 0, 0], port)).await;
}
