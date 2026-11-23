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
    let large = warp::path!("large-json")
        .and(warp::get())
        .and(warp::query::<L>())
        .map(|l: L| {
            let mut n = l.n.unwrap_or(0);
            let seed = l.seed.unwrap_or(0);
            if !(0..=1_000_000).contains(&n) {
                n = 0;
            }
            let items: Vec<Item> =
                (0..n).map(|i| Item { id: i, name: format!("item-{}", i), value: seed + 2 * i, tags: ["a", "b", "c"] }).collect();
            warp::reply::json(&items).into_response()
        });

    let routes = plaintext.or(json).unify().or(query).unify().or(route).unify().or(post).unify().or(headers).unify().or(large).unify();
    warp::serve(routes).run(([0, 0, 0, 0], port)).await;
}
