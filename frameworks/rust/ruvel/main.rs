mod payload;

use ruvel::{
    http::{Request, Response, Status},
    routing::Router,
};

fn text(status: Status, content_type: &str, body: Vec<u8>) -> Response {
    Response::new(status).header("Content-Type", content_type).text(String::from_utf8(body).unwrap_or_default())
}

fn json(body: Vec<u8>) -> Response {
    text(Status::Ok, "application/json", body)
}

fn routes(router: &mut Router) {
    router.get("/plaintext", |_req| async move { text(Status::Ok, "text/plain; charset=utf-8", b"Hello, World!".to_vec()) });
    router.get("/json", |_req| async move { json(payload::message()) });
    router.get("/query", |req: Request| async move { json(payload::query(req.query_string().unwrap_or_default())) });
    router.get("/route/{id}", |req: Request| async move { json(payload::route(req.param("id").unwrap_or("0"))) });
    router.post("/json", |req: Request| async move {
        match payload::post(req.body()) {
            Some(v) => json(v),
            None => Response::new(Status::BadRequest),
        }
    });
    router.get("/headers", |req: Request| async move {
        let id = req.header("x-bench-id").unwrap_or("").to_string();
        let name = req.header("x-bench-name").unwrap_or("").to_string();
        json(payload::headers(&id, &name)).header("X-Echo-Id", &id)
    });
    router.get("/large-json", |req: Request| async move { json(payload::large(req.query_string().unwrap_or_default())) });
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let mut router = Router::new();
    routes(&mut router);
    ruvel::serve(router, ("0.0.0.0", payload::port())).await
}
