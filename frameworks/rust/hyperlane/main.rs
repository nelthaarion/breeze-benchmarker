use hyperlane::*;

mod payload;

fn init_server_config() -> ServerConfig {
    let mut server_config: ServerConfig = ServerConfig::default();
    server_config.set_address(Server::format_bind_address(DEFAULT_HOST, payload::port()));
    server_config.set_nodelay(Some(true));
    server_config
}

fn init_request_config() -> RequestConfig {
    RequestConfig::low_security()
}

fn respond(ctx: &mut Context, content_type: &str, body: Vec<u8>) {
    ctx.get_mut_response().set_status_code(200).set_header("content-type", content_type).set_body(body);
}

#[route("/plaintext")]
struct Plain;

impl ServerHook for Plain {
    async fn new(_: &mut Stream, _: &mut Context) -> Self {
        Self
    }

    async fn handle(self, _: &mut Stream, ctx: &mut Context) -> Status {
        if !ctx.get_request().get_method().is_get() {
            ctx.get_mut_response().set_status_code(if ctx.get_request().get_method().is_get() || ctx.get_request().get_method().is_post() { 405 } else { 404 });
            return Status::Continue;
        }
        respond(ctx, "text/plain; charset=utf-8", b"Hello, World!".to_vec());
        Status::Continue
    }
}


#[route("/query")]
struct Query;

impl ServerHook for Query {
    async fn new(_: &mut Stream, _: &mut Context) -> Self {
        Self
    }

    async fn handle(self, _: &mut Stream, ctx: &mut Context) -> Status {
        if !ctx.get_request().get_method().is_get() {
            ctx.get_mut_response().set_status_code(if ctx.get_request().get_method().is_get() || ctx.get_request().get_method().is_post() { 405 } else { 404 });
            return Status::Continue;
        }
        let q = ctx.get_request().get_query_string();
        respond(ctx, "application/json", payload::query(&q));
        Status::Continue
    }
}

#[route("/route/{id}")]
struct RouteId;

impl ServerHook for RouteId {
    async fn new(_: &mut Stream, _: &mut Context) -> Self {
        Self
    }

    async fn handle(self, _: &mut Stream, ctx: &mut Context) -> Status {
        if !ctx.get_request().get_method().is_get() {
            ctx.get_mut_response().set_status_code(if ctx.get_request().get_method().is_get() || ctx.get_request().get_method().is_post() { 405 } else { 404 });
            return Status::Continue;
        }
        let id: String = ctx.get_route_param("id");
        respond(ctx, "application/json", payload::route(&id));
        Status::Continue
    }
}

#[route("/headers")]
struct Headers;

impl ServerHook for Headers {
    async fn new(_: &mut Stream, _: &mut Context) -> Self {
        Self
    }

    async fn handle(self, _: &mut Stream, ctx: &mut Context) -> Status {
        if !ctx.get_request().get_method().is_get() {
            ctx.get_mut_response().set_status_code(if ctx.get_request().get_method().is_get() || ctx.get_request().get_method().is_post() { 405 } else { 404 });
            return Status::Continue;
        }
        let id = ctx.get_request().try_get_header_back("x-bench-id").unwrap_or_default();
        let name = ctx.get_request().try_get_header_back("x-bench-name").unwrap_or_default();
        respond(ctx, "application/json", payload::headers(&id, &name));
        ctx.get_mut_response().set_header("x-echo-id", id);
        Status::Continue
    }
}

#[route("/large-json")]
struct Large;

impl ServerHook for Large {
    async fn new(_: &mut Stream, _: &mut Context) -> Self {
        Self
    }

    async fn handle(self, _: &mut Stream, ctx: &mut Context) -> Status {
        if !ctx.get_request().get_method().is_get() {
            ctx.get_mut_response().set_status_code(if ctx.get_request().get_method().is_get() || ctx.get_request().get_method().is_post() { 405 } else { 404 });
            return Status::Continue;
        }
        let q = ctx.get_request().get_query_string();
        respond(ctx, "application/json", payload::large(&q));
        Status::Continue
    }
}

// POST /json shares the path of GET /json, so one route handles both methods.
#[route("/json")]
struct JsonBoth;

impl ServerHook for JsonBoth {
    async fn new(_: &mut Stream, _: &mut Context) -> Self {
        Self
    }

    async fn handle(self, _: &mut Stream, ctx: &mut Context) -> Status {
        if ctx.get_request().get_method().is_post() {
            let body = ctx.get_request().get_body().to_vec();
            match payload::post(&body) {
                Some(v) => respond(ctx, "application/json", v),
                None => {
                    ctx.get_mut_response().set_status_code(400);
                }
            }
        } else if ctx.get_request().get_method().is_get() {
            respond(ctx, "application/json", payload::message());
        } else {
            ctx.get_mut_response().set_status_code(405);
        }
        Status::Continue
    }
}

#[response_middleware]
struct Send;

impl ServerHook for Send {
    async fn new(_: &mut Stream, _: &mut Context) -> Self {
        Self
    }

    async fn handle(self, stream: &mut Stream, ctx: &mut Context) -> Status {
        let data: Vec<u8> = ctx.get_mut_response().build();
        if stream.try_send(data).await.is_err() {
            stream.set_closed(true);
            return Status::Reject;
        }
        Status::Continue
    }
}

#[hyperlane(server: Server)]
#[tokio::main]
async fn main() {
    server.server_config(init_server_config()).request_config(init_request_config()).run().await.unwrap().wait().await;
}
