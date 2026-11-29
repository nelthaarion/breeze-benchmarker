use serde::{Deserialize, Serialize};

// Response bodies shared by the low-level servers that hand us the raw query string / body bytes.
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

pub fn query_values(name: &str, age: &str) -> Vec<u8> {
    let age: i64 = age.parse().unwrap_or(0);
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


pub fn port() -> u16 {
    std::env::var("PORT").ok().and_then(|p| p.parse().ok()).unwrap_or(8080)
}

// --- cached routes ---

/// The complete plaintext payload, prepared before the server starts accepting
/// requests (a static in the binary) and kept in memory for the life of the
/// process; the /cached-plaintext handler only replays it.
pub const CACHED_PLAINTEXT: &[u8] = b"Hello, World!";
pub const CACHED_PLAINTEXT_STR: &str = "Hello, World!";

/// The key covers every input the /cached-query response depends on: the exact
/// name and the parsed age, the same two parameters query_values() reads.
#[derive(PartialEq, Eq, Hash, Clone)]
pub struct QueryKey {
    pub name: String,
    pub age: i64,
}

/// A bounded, thread-safe cache of complete serialized JSON responses (the
/// server answers requests from many tokio tasks at once). One arbitrary entry
/// is evicted when the capacity is reached, which keeps memory bounded; the
/// benchmark's ~256-key working set never reaches it.
pub struct ResponseCache {
    inner: std::sync::Mutex<CacheInner>,
}

struct CacheInner {
    m: std::collections::HashMap<QueryKey, Vec<u8>>,
}

const CACHE_CAP: usize = 8192;

impl ResponseCache {
    pub fn new() -> Self {
        Self { inner: std::sync::Mutex::new(CacheInner { m: std::collections::HashMap::new() }) }
    }

    /// Hit: a clone of the cached serialized response (the response body must
    /// be owned by the response, the cache keeps its copy).
    pub fn get(&self, k: &QueryKey) -> Option<Vec<u8>> {
        self.inner.lock().unwrap().m.get(k).cloned()
    }

    pub fn put(&self, k: QueryKey, body: Vec<u8>) {
        let mut g = self.inner.lock().unwrap();
        if g.m.len() >= CACHE_CAP {
            // bound the cache: drop one arbitrary entry
            if let Some(old) = g.m.keys().next().cloned() {
                g.m.remove(&old);
            }
        }
        g.m.insert(k, body);
    }
}

/// The process-wide query response cache, initialized on first use.
pub static QUERY_CACHE: std::sync::OnceLock<ResponseCache> = std::sync::OnceLock::new();

/// The /cached-query response: the cached serialized JSON for (name, age), built
/// on a miss exactly like query_values() builds it.
pub fn cached_query_values(name: &str, age: &str) -> Vec<u8> {
    let parsed: i64 = age.parse().unwrap_or(0);
    let cache = QUERY_CACHE.get_or_init(ResponseCache::new);
    let key = QueryKey { name: name.to_string(), age: parsed };
    if let Some(body) = cache.get(&key) {
        return body;
    }
    let body = query_values(name, age);
    cache.put(key, body.clone());
    body
}
