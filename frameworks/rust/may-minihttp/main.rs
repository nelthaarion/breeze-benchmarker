mod payload;

use may_minihttp::{HttpServer, HttpService, Request, Response};
use std::collections::HashSet;
use std::io::{self, Read};
use std::sync::Mutex;

static INTERNED: Mutex<Option<HashSet<&'static str>>> = Mutex::new(None);

// Response headers must be &'static str: hand out one leaked string per distinct header line.
fn interned(line: String) -> &'static str {
    let mut guard = INTERNED.lock().unwrap();
    let set = guard.get_or_insert_with(HashSet::new);
    if let Some(s) = set.get(line.as_str()) {
        return s;
    }
    let s: &'static str = Box::leak(line.into_boxed_str());
    set.insert(s);
    s
}

fn header_of(req: &Request, name: &str) -> String {
    req.headers()
        .iter()
        .find(|h| h.name.eq_ignore_ascii_case(name))
        .map(|h| String::from_utf8_lossy(h.value).into_owned())
        .unwrap_or_default()
}

fn json(rsp: &mut Response, body: Vec<u8>) {
    rsp.header("Content-Type: application/json");
    rsp.body_vec(body);
}

#[derive(Clone)]
struct Svc;

impl HttpService for Svc {
    fn call(&mut self, req: Request, rsp: &mut Response) -> io::Result<()> {
        let method = req.method().to_string();
        let full = req.path().to_string();
        let (path, q) = full.split_once('?').unwrap_or((full.as_str(), ""));
        match (method.as_str(), path) {
            ("GET", "/plaintext") => {
                rsp.header("Content-Type: text/plain; charset=utf-8");
                rsp.body("Hello, World!");
            }
            ("GET", "/json") => json(rsp, payload::message()),
            ("GET", "/query") => json(rsp, payload::query(q)),
            ("GET", "/cached-plaintext") => {
                rsp.header("Content-Type: text/plain; charset=utf-8");
                // rsp.body takes &'static str, so replay the prepared &str constant.
                rsp.body(payload::CACHED_PLAINTEXT_STR);
            }
            ("GET", "/cached-query") => json(rsp, payload::cached_query(q)),
            ("GET", p) if p.starts_with("/route/") && p.len() > 7 && !p[7..].contains('/') => json(rsp, payload::route(&p[7..])),
            ("POST", "/json") => {
                let mut buf = Vec::new();
                req.body().read_to_end(&mut buf)?;
                match payload::post(&buf) {
                    Some(v) => json(rsp, v),
                    None => {
                        rsp.status_code(400, "Bad Request");
                    }
                }
            }
            ("GET", "/headers") => {
                let id = header_of(&req, "x-bench-id");
                let name = header_of(&req, "x-bench-name");
                rsp.header(interned(format!("X-Echo-Id: {}", id)));
                json(rsp, payload::headers(&id, &name));
            }
            (_, "/plaintext" | "/json" | "/query" | "/headers") => {
                rsp.status_code(405, "Method Not Allowed");
            }
            _ => {
                rsp.status_code(404, "Not Found");
            }
        }
        Ok(())
    }
}

fn main() {
    let server = HttpServer(Svc).start(format!("0.0.0.0:{}", payload::port())).unwrap();
    server.join().unwrap();
}
