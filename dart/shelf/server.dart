import 'dart:convert';

import 'package:shelf/shelf.dart';
import 'package:shelf/shelf_io.dart' as shelf_io;
import 'package:shelf_router/shelf_router.dart';

import 'cluster.dart';

const _cachedQueries = <String, String>{
  'abcdefgh': 'abcdefgh',
  'ijklmnop': 'ijklmnop',
  'qrstuvwx': 'qrstuvwx',
};

void main() {
  scale(startServer);
}

void startServer() async {
  var app = Router();

  app.get('/', (Request request) => Response.ok(''));
  app.post('/user', (Request request) => Response.ok(''));
  app.get('/user/<user>', (Request request, String user) => Response.ok(user));

  app.get('/bench/plaintext', (Request request) =>
      Response.ok('Hello, World!', headers: {'content-type': 'text/plain'}));

  app.post('/bench/json', (Request request) async {
    final decoded = jsonDecode(await request.readAsString());
    return Response.ok(jsonEncode(decoded),
        headers: {'content-type': 'application/json'});
  });

  app.get('/bench/query', (Request request) => Response.ok(
      request.url.queryParameters['seed'] ?? '',
      headers: {'content-type': 'text/plain'}));

  app.get('/bench/path/<id>', (Request request, String id) =>
      Response.ok(id, headers: {'content-type': 'text/plain'}));

  app.get('/bench/cached/plaintext', (Request request) =>
      Response.ok('Hello, World!', headers: {'content-type': 'text/plain'}));

  app.get('/bench/cached/query', (Request request) {
    final value = _cachedQueries[request.url.queryParameters['key']];
    if (value == null) return Response.notFound('');
    return Response.ok(value, headers: {'content-type': 'text/plain'});
  });

  await shelf_io.serve(app, '0.0.0.0', 3000, shared: true);
}
