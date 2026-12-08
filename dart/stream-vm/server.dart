import 'dart:convert';
import 'dart:io';
import 'dart:isolate';

import 'package:stream/stream.dart';

const _cachedQueries = <String, String>{
  'abcdefgh': 'abcdefgh',
  'ijklmnop': 'ijklmnop',
  'qrstuvwx': 'qrstuvwx',
};

final uriMapping = <String, dynamic>{
  'get:/': (HttpConnect connect) {},
  'get:/user/(?<id>[^/]+)': (HttpConnect connect) {
    connect.response.write(DefaultRouter.getNamedGroup(connect, 'id'));
  },
  'post:/user': (HttpConnect connect) {},
  'get:/bench/plaintext': (HttpConnect connect) {
    connect.response
      ..headers.contentType = ContentType('text', 'plain')
      ..write('Hello, World!');
  },
  'post:/bench/json': (HttpConnect connect) async {
    final bytes = await connect.request.fold<List<int>>(
      <int>[],
      (all, chunk) => all..addAll(chunk),
    );
    connect.response
      ..headers.contentType = ContentType('application', 'json')
      ..write(utf8.decode(bytes));
  },
  'get:/bench/query': (HttpConnect connect) {
    connect.response
      ..headers.contentType = ContentType('text', 'plain')
      ..write(connect.request.uri.queryParameters['seed'] ?? '');
  },
  'get:/bench/path/(?<id>[^/]+)': (HttpConnect connect) {
    connect.response
      ..headers.contentType = ContentType('text', 'plain')
      ..write(DefaultRouter.getNamedGroup(connect, 'id') ?? '');
  },
  'get:/bench/cached/plaintext': (HttpConnect connect) {
    connect.response
      ..headers.contentType = ContentType('text', 'plain')
      ..write('Hello, World!');
  },
  'get:/bench/cached/query': (HttpConnect connect) {
    final key = connect.request.uri.queryParameters['key'] ?? '';
    final value = _cachedQueries[key];
    if (value == null) {
      connect.response.statusCode = HttpStatus.notFound;
      return;
    }
    connect.response
      ..headers.contentType = ContentType('text', 'plain')
      ..write(value);
  },
};

Future<void> runServer([Object? _]) async {
  await StreamServer(uriMapping: uriMapping).start(
    address: InternetAddress.anyIPv4,
    port: 3000,
    shared: true,
  );
}

Future<void> main() async {
  for (int i = Platform.numberOfProcessors - 1; i > 0; i--) {
    await Isolate.spawn(runServer, null);
  }

  await runServer();
}
