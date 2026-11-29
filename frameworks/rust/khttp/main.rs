mod payload;

use khttp::{Headers, Method::*, Server};

fn main() {
    let mut app = Server::builder(format!("0.0.0.0:{}", payload::port()).as_str()).unwrap();

    app.route(Get, "/plaintext", |_, res| {
        let mut h = Headers::new();
        h.add(Headers::CONTENT_TYPE, b"text/plain; charset=utf-8");
        res.ok(&h, b"Hello, World!")
    });
    app.route(Get, "/json", |_, res| {
        let mut h = Headers::new();
        h.add(Headers::CONTENT_TYPE, b"application/json");
        res.ok(&h, payload::message())
    });
    app.route(Get, "/query", |ctx, res| {
        let mut h = Headers::new();
        h.add(Headers::CONTENT_TYPE, b"application/json");
        res.ok(&h, payload::query(ctx.uri.query().unwrap_or("")))
    });
    // Replay the payload prepared before startup; cache the /query response bytes.
    app.route(Get, "/cached-plaintext", |_, res| {
        let mut h = Headers::new();
        h.add(Headers::CONTENT_TYPE, b"text/plain; charset=utf-8");
        res.ok(&h, payload::CACHED_PLAINTEXT)
    });
    app.route(Get, "/cached-query", |ctx, res| {
        let mut h = Headers::new();
        h.add(Headers::CONTENT_TYPE, b"application/json");
        res.ok(&h, payload::cached_query(ctx.uri.query().unwrap_or("")))
    });
    app.route(Get, "/route/:id", |ctx, res| {
        let mut h = Headers::new();
        h.add(Headers::CONTENT_TYPE, b"application/json");
        res.ok(&h, payload::route(ctx.params.get("id").unwrap_or("0")))
    });
    app.route(Post, "/json", |mut ctx, res| {
        let mut h = Headers::new();
        h.add(Headers::CONTENT_TYPE, b"application/json");
        let body = ctx.body().vec()?;
        match payload::post(&body) {
            Some(v) => res.ok(&h, v),
            None => res.send(&khttp::Status::BAD_REQUEST, &h, b""),
        }
    });
    app.route(Get, "/headers", |ctx, res| {
        let id = ctx.headers.get("x-bench-id").unwrap_or(b"").to_vec();
        let name = ctx.headers.get("x-bench-name").unwrap_or(b"").to_vec();
        let mut h = Headers::new();
        h.add(Headers::CONTENT_TYPE, b"application/json");
        h.add("X-Echo-Id", id.as_slice());
        res.ok(&h, payload::headers(&String::from_utf8_lossy(&id), &String::from_utf8_lossy(&name)))
    });

    app.build().serve_epoll().unwrap();
}
