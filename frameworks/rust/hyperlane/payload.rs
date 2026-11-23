use serde::{Deserialize, Serialize};

// Response bodies shared by the low-level servers that hand us the raw query string / body bytes.
#[derive(Serialize)]
struct Item {
    id: i64,
    name: String,
    value: i64,
    tags: [&'static str; 3],
}

#[derive(Deserialize)]
struct PostIn {
    name: String,
    values: Vec<i64>,
}

pub fn param(query: &str, key: &str) -> Option<String> {
    form_urlencoded::parse(query.as_bytes()).find(|(k, _)| k == key).map(|(_, v)| v.into_owned())
}

pub fn message() -> Vec<u8> {
    serde_json::to_vec(&serde_json::json!({ "message": "Hello, World!" })).unwrap()
}

pub fn query(q: &str) -> Vec<u8> {
    let name = param(q, "name").unwrap_or_default();
    let age: i64 = param(q, "age").and_then(|v| v.parse().ok()).unwrap_or(0);
    serde_json::to_vec(&serde_json::json!({ "name": name, "age": age })).unwrap()
}

pub fn route(id: &str) -> Vec<u8> {
    let id: i64 = id.parse().unwrap_or(0);
    serde_json::to_vec(&serde_json::json!({ "id": id })).unwrap()
}

pub fn post(body: &[u8]) -> Option<Vec<u8>> {
    let i: PostIn = serde_json::from_slice(body).ok()?;
    let sum: i64 = i.values.iter().sum();
    Some(serde_json::to_vec(&serde_json::json!({ "name": i.name, "count": i.values.len(), "sum": sum })).unwrap())
}

pub fn headers(id: &str, name: &str) -> Vec<u8> {
    serde_json::to_vec(&serde_json::json!({ "id": id, "name": name })).unwrap()
}

pub fn large(q: &str) -> Vec<u8> {
    let mut n: i64 = param(q, "n").and_then(|v| v.parse().ok()).unwrap_or(0);
    let seed: i64 = param(q, "seed").and_then(|v| v.parse().ok()).unwrap_or(0);
    if !(0..=1_000_000).contains(&n) {
        n = 0;
    }
    let items: Vec<Item> = (0..n)
        .map(|i| Item { id: i, name: format!("item-{}", i), value: seed + 2 * i, tags: ["a", "b", "c"] })
        .collect();
    serde_json::to_vec(&items).unwrap()
}

pub fn port() -> u16 {
    std::env::var("PORT").ok().and_then(|p| p.parse().ok()).unwrap_or(8080)
}
