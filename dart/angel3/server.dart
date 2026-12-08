import 'dart:convert';
import 'dart:io';
import 'dart:isolate';

import 'package:angel3_framework/angel3_framework.dart';
import 'package:angel3_framework/http.dart';
import 'package:logging/logging.dart';

const _cachedQueries = <String, String>{
  'abcdefgh': 'abcdefgh',
  'ijklmnop': 'ijklmnop',
  'qrstuvwx': 'qrstuvwx',
};

Future<void> runServer([Object? _]) async {
  final app = Angel(
    environment: const AngelEnvironment('production'),
    logger: Logger.detached('angel'),
  );

  app.get('/', (req, res) {});
  app.get('/user/:id', (req, res) {
    res.write(req.params['id']);
  });
  app.post('/user', (req, res) {});

  app.get('/bench/plaintext', (req, res) {
    res.headers['content-type'] = 'text/plain';
    res.write('Hello, World!');
  });

  app.post('/bench/json', (req, res) async {
    final chunks = await req.body!.toList();
    final bytes = chunks.expand((chunk) => chunk).toList(growable: false);
    res.headers['content-type'] = 'application/json';
    res.write(utf8.decode(bytes));
  });

  app.get('/bench/query', (req, res) {
    res.headers['content-type'] = 'text/plain';
    res.write(req.queryParameters['seed']?.toString() ?? '');
  });

  app.get('/bench/path/:id', (req, res) {
    res.headers['content-type'] = 'text/plain';
    res.write(req.params['id']?.toString() ?? '');
  });

  app.get('/bench/cached/plaintext', (req, res) {
    res.headers['content-type'] = 'text/plain';
    res.write('Hello, World!');
  });

  app.get('/bench/cached/query', (req, res) {
    final value = _cachedQueries[req.queryParameters['key']?.toString() ?? ''];
    if (value == null) {
      res.statusCode = HttpStatus.notFound;
      return;
    }
    res.headers['content-type'] = 'text/plain';
    res.write(value);
  });

  await AngelHttp.custom(
    app,
    startShared,
    useZone: false,
  ).startServer(InternetAddress.anyIPv4, 3000);
}

Future<void> main() async {
  for (int i = Platform.numberOfProcessors - 1; i > 0; i--) {
    await Isolate.spawn(runServer, null);
  }

  await runServer();
}
