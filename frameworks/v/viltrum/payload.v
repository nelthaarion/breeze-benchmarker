module main

import json
import net.urllib
import os

struct PostIn {
	name   string
	values []i64
}


pub fn port() int {
	p := os.getenv('PORT')
	return if p.len > 0 { p.int() } else { 8080 }
}

pub fn query_param(q string, key string) string {
	for pair in q.split('&') {
		kv := pair.split_nth('=', 2)
		if kv.len == 2 && (urllib.query_unescape(kv[0]) or { '' }) == key {
			return urllib.query_unescape(kv[1]) or { '' }
		}
	}
	return ''
}

pub fn message_json() string {
	return '{"message":"Hello, World!"}'
}

pub fn query_json(q string) string {
	return '{"name":${json.encode(query_param(q, 'name'))},"age":${query_param(q, 'age').i64()}}'
}

pub fn route_json(id string) string {
	return '{"id":${id.i64()}}'
}

pub fn post_json(body string) ?string {
	i := json.decode(PostIn, body) or { return none }
	mut sum := i64(0)
	for v in i.values {
		sum += v
	}
	return '{"name":${json.encode(i.name)},"count":${i.values.len},"sum":${sum}}'
}

pub fn headers_json(id string, name string) string {
	return '{"id":${json.encode(id)},"name":${json.encode(name)}}'
}

