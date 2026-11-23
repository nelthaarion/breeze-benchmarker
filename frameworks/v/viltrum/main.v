module main

import viltrum

fn main() {
	mut app := viltrum.new()
	app.get('/plaintext', fn (mut c viltrum.Ctx) {
		c.text(200, 'Hello, World!')
	})
	app.get('/json', fn (mut c viltrum.Ctx) {
		c.set_header('Content-Type', 'application/json')
		c.text(200, message_json())
	})
	app.get('/query', fn (mut c viltrum.Ctx) {
		c.set_header('Content-Type', 'application/json')
		c.text(200, query_json(c.raw_query()))
	})
	app.get('/route/:id', fn (mut c viltrum.Ctx) {
		c.set_header('Content-Type', 'application/json')
		c.text(200, route_json(c.param('id') or { '0' }))
	})
	app.post('/json', fn (mut c viltrum.Ctx) {
		if r := post_json(c.body()) {
			c.set_header('Content-Type', 'application/json')
			c.text(200, r)
		} else {
			c.no_content(400)
		}
	})
	app.get('/headers', fn (mut c viltrum.Ctx) {
		id := c.header('X-Bench-Id') or { '' }
		c.set_header('Content-Type', 'application/json')
		c.set_header('X-Echo-Id', id)
		c.text(200, headers_json(id, c.header('X-Bench-Name') or { '' }))
	})
	app.get('/large-json', fn (mut c viltrum.Ctx) {
		c.set_header('Content-Type', 'application/json')
		c.text(200, large_json(c.raw_query()))
	})
	app.listen('0.0.0.0:${port()}') or { panic(err) }
}
