mod payload;

use http_body_util::{BodyExt, Full};
use hyper::{body::Bytes, header, server, service::service_fn, Method, Request, Response, StatusCode};
use hyper_util::rt::TokioIo;
use std::net::SocketAddr;
use tokio::net::TcpListener;

fn reply(status: StatusCode, content_type: &str, body: Vec<u8>) -> Response<Full<Bytes>> {
    Response::builder()
        .status(status)
        .header(header::CONTENT_TYPE, content_type)
        .body(Full::new(Bytes::from(body)))
        .unwrap()
}

fn json(body: Vec<u8>) -> Response<Full<Bytes>> {
    reply(StatusCode::OK, "application/json", body)
}

fn empty(status: StatusCode) -> Response<Full<Bytes>> {
    Response::builder().status(status).body(Full::new(Bytes::new())).unwrap()
}

async fn handle(req: Request<hyper::body::Incoming>) -> Result<Response<Full<Bytes>>, hyper::Error> {
    let (parts, body) = req.into_parts();
    let q = parts.uri.query().unwrap_or("");
    let path = parts.uri.path();
    let res = match (&parts.method, path) {
        (&Method::GET, "/plaintext") => reply(StatusCode::OK, "text/plain; charset=utf-8", b"Hello, World!".to_vec()),
        (&Method::GET, "/json") => json(payload::message()),
        (&Method::GET, "/query") => json(payload::query(q)),
        (&Method::GET, "/cached-plaintext") => {
            // Serve the prepared static payload without copying it.
            Response::builder()
                .status(StatusCode::OK)
                .header(header::CONTENT_TYPE, "text/plain; charset=utf-8")
                .body(Full::new(Bytes::from_static(payload::CACHED_PLAINTEXT)))
                .unwrap()
        }
        (&Method::GET, "/cached-query") => json(payload::cached_query(q)),
        (&Method::GET, p) if p.starts_with("/route/") && p.len() > 7 && !p[7..].contains('/') => json(payload::route(&p[7..])),
        (&Method::POST, "/json") => {
            let bytes = body.collect().await?.to_bytes();
            match payload::post(&bytes) {
                Some(v) => json(v),
                None => empty(StatusCode::BAD_REQUEST),
            }
        }
        (&Method::GET, "/headers") => {
            let get = |k: &str| parts.headers.get(k).and_then(|v| v.to_str().ok()).unwrap_or("").to_string();
            let id = get("x-bench-id");
            let mut r = json(payload::headers(&id, &get("x-bench-name")));
            if let Ok(v) = header::HeaderValue::from_str(&id) {
                r.headers_mut().insert("x-echo-id", v);
            }
            r
        }
        (_, "/plaintext" | "/json" | "/query" | "/headers") => empty(StatusCode::METHOD_NOT_ALLOWED),
        _ => empty(StatusCode::NOT_FOUND),
    };
    Ok(res)
}

#[tokio::main]
async fn main() -> Result<(), std::io::Error> {
    let addr = SocketAddr::from(([0, 0, 0, 0], payload::port()));
    let listener = TcpListener::bind(addr).await?;
    loop {
        let (stream, _) = listener.accept().await?;
        let io = TokioIo::new(stream);
        tokio::task::spawn(async move {
            let _ = server::conn::http1::Builder::new().pipeline_flush(true).serve_connection(io, service_fn(handle)).await;
        });
    }
}
