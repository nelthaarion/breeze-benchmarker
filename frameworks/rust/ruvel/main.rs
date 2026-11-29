mod payload;

use ruvel::{foundation::Application, http::{Request, Response}};
use tokio::net::TcpListener;

fn text(body: Vec<u8>) -> Response {
    Response::ok().text(String::from_utf8(body).unwrap_or_default())
}

fn json(body: Vec<u8>) -> Response {
    let value: serde_json::Value = serde_json::from_slice(&body).unwrap_or(serde_json::Value::Null);
    Response::ok().json(value.to_string())
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let app = Application::configure("")
        .with_routing(|routing| {
            routing.web(|router| {
                router.get("/plaintext", |_req| async move {
                    text(b"Hello, World!".to_vec())
                });
                router.get("/json", |_req| async move { json(payload::message()) });
                router.get("/query", |req: Request| async move {
                    json(payload::query(&req.query))
                });
                // Replay the payload prepared before startup; cache the /query response bytes.
                router.get("/cached-plaintext", |_req| async move {
                    text(payload::CACHED_PLAINTEXT.to_vec())
                });
                router.get("/cached-query", |req: Request| async move {
                    json(payload::cached_query(&req.query))
                });
                router.get("/route/{id}", |req: Request| async move {
                    json(payload::route(req.param("id").unwrap_or("0")))
                });
                router.post("/json", |req: Request| async move {
                    match payload::post(&req.body) {
                        Some(value) => json(value),
                        None => Response::bad_request(),
                    }
                });
                router.get("/headers", |req: Request| async move {
                    let id = req.header("x-bench-id").unwrap_or("");
                    let name = req.header("x-bench-name").unwrap_or("");
                    json(payload::headers(id, name)).header("X-Echo-Id", id.to_owned())
                });
            });
        })
        .create();

    let listener = TcpListener::bind(("0.0.0.0", payload::port())).await?;
    app.serve(listener).await?;
    Ok(())
}
