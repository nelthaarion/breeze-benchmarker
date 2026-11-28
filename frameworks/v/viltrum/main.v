module main

import viltrum

fn main() {
        mut app := viltrum.new()
        app.get('/plaintext', fn (mut c viltrum.Ctx) {
                c.text(200, 'Hello, World!')
        })
        app.get('/json', fn (mut c viltrum.Ctx) {
                c.bytes(200, 'application/json', message_json().bytes())
        })
        app.get('/query', fn (mut c viltrum.Ctx) {
                c.bytes(200, 'application/json', query_json(c.query()).bytes())
        })
        app.get('/route/:id', fn (mut c viltrum.Ctx) {
                c.bytes(200, 'application/json', route_json(c.param('id') or { '0' }).bytes())
        })
        app.post('/json', fn (mut c viltrum.Ctx) {
                if r := post_json(c.body_text()) {
                        c.bytes(200, 'application/json', r.bytes())
                } else {
                        c.no_content(400)
                }
        })
        app.get('/headers', fn (mut c viltrum.Ctx) {
                id := c.header('X-Bench-Id') or { '' }
                c.set_header('X-Echo-Id', id)
                c.bytes(200, 'application/json', headers_json(id, c.header('X-Bench-Name') or { '' }).bytes())
        })
        app.get('/cached-plaintext', fn (mut c viltrum.Ctx) {
                c.text(200, cached_plaintext)
        })
        app.get('/cached-query', fn (mut c viltrum.Ctx) {
                c.bytes(200, 'application/json', cached_query_json(c.query()).bytes())
        })
        app.listen('0.0.0.0:${port()}') or { panic(err) }
}
