module main

import json
import net.urllib
import os
import sync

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


// The complete plaintext payload, prepared before the server starts (a
// constant); the /cached-plaintext handler only replays it.
pub const cached_plaintext = 'Hello, World!'

// A bounded, thread-safe cache of complete serialized JSON responses: both
// servers run one worker thread per CPU with its own event loop, so the map is
// shared across workers and guarded by a mutex. One arbitrary entry is evicted
// when the capacity is reached, which bounds memory; the benchmark's ~256-key
// working set never reaches it. The key covers every input the response depends
// on: the exact name and the parsed age, the same two parameters query_json
// reads.
const query_cache_cap = 8192

mut query_cache := map[string]string{}
mut query_cache_mu := sync.new_mutex()

pub fn cached_query_json(q string) string {
	name := query_param(q, 'name')
	age := query_param(q, 'age').i64()
	key := '${name.len}:${name}|${age}'
	query_cache_mu.lock()
	hit := query_cache[key] or { '' }
	if hit != '' {
		query_cache_mu.unlock()
		return hit
	}
	query_cache_mu.unlock()
	body := query_json(q)
	query_cache_mu.lock()
	if query_cache.len >= query_cache_cap {
		// bound the cache: drop one arbitrary entry
		for k, _ in query_cache {
			query_cache.delete(k)
			break
		}
	}
	query_cache[key] = body
	query_cache_mu.unlock()
	return body
}
