import 'dart:io';

import 'package:dox_core/dox_core.dart';

class AppRouter extends Router {
  static const cachedQueries = <String, String>{
    'abcdefgh': 'abcdefgh',
    'ijklmnop': 'ijklmnop',
    'qrstuvwx': 'qrstuvwx',
  };

  @override
  void register() {
    Route.get('/', (DoxRequest req) => '');
    Route.get('/user/{id}', (String id) => id);
    Route.post('/user', (DoxRequest req) => '');

    Route.get('/bench/plaintext', (DoxRequest req) =>
        response('Hello, World!').contentType(ContentType.text));

    Route.post('/bench/json', (DoxRequest req) =>
        response(req.body).contentType(ContentType.json));

    Route.get('/bench/query', (DoxRequest req) =>
        response(req.query['seed']?.toString() ?? '')
            .contentType(ContentType.text));

    Route.get('/bench/path/{id}', (DoxRequest req, String id) =>
        response(id).contentType(ContentType.text));

    Route.get('/bench/cached/plaintext', (DoxRequest req) =>
        response('Hello, World!').contentType(ContentType.text));

    Route.get('/bench/cached/query', (DoxRequest req) {
      final value = cachedQueries[req.query['key']?.toString() ?? ''];
      if (value == null) return response('').statusCode(HttpStatus.notFound);
      return response(value).contentType(ContentType.text);
    });
  }
}

Future<void> main() async {
  Dox().initialize(AppConfig(
    appKey: 'benchmarkbenchmarkbenchmark12345',
    serverPort: 3000,
    routers: <Router>[AppRouter()],
    logger: LoggerConfig(enabled: false),
  ));
  await Dox().startServer();
}
