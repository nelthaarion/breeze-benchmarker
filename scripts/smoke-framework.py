#!/usr/bin/env python3
"""Check the six benchmark routes on a running server, reusing one HTTP connection."""
import argparse
import http.client
import json

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('port', type=int)
parser.add_argument('--host', default='127.0.0.1')
args = parser.parse_args()
conn = http.client.HTTPConnection(args.host, args.port, timeout=5)


def check(method, path, expected, request_headers=None, body=None, echo=None):
    conn.request(method, path, body=body, headers=request_headers or {})
    resp = conn.getresponse()
    raw = resp.read()
    assert resp.status == 200, (method, path, resp.status, raw)
    expected_type = 'text/plain' if isinstance(expected, str) else 'application/json'
    assert (resp.getheader('Content-Type') or '').lower().startswith(expected_type), (path, resp.getheaders())
    actual = raw.decode() if isinstance(expected, str) else json.loads(raw)
    assert actual == expected, (method, path, actual, expected)
    if echo is not None:
        assert resp.getheader('X-Echo-Id') == echo, (path, resp.getheaders())


try:
    check('GET', '/plaintext', 'Hello, World!')
    check('GET', '/json', {'message': 'Hello, World!'})
    check('GET', '/query?name=Alice%20Smith&age=21', {'name': 'Alice Smith', 'age': 21})
    check('GET', '/route/42', {'id': 42})
    for name, values in [('first', [1, 2]), ('second payload', [7, -5, 11]), ('x', [0])]:
        check('POST', '/json', {'name': name, 'count': len(values), 'sum': sum(values)},
              {'Content-Type': 'application/json'}, json.dumps({'name': name, 'values': values}))
    check('GET', '/headers', {'id': 'abc', 'name': 'Ada'},
          {'X-Bench-Id': 'abc', 'X-Bench-Name': 'Ada'}, echo='abc')
finally:
    conn.close()

print('PASS: all six routes, including repeated POSTs of varying lengths')
