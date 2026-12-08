import 'dart:convert';
import 'dart:io';

import 'package:relic/relic.dart';
import 'package:relic_native/relic_native.dart';

const _cachedQueries = <String, String>{
  'abcdefgh': 'abcdefgh',
  'ijklmnop': 'ijklmnop',
  'qrstuvwx': 'qrstuvwx',
};

Future<void> main() async {
  final app = RelicApp()
    ..get('/', (_) => Response.ok())
    ..post('/user', (_) => Response.ok())
    ..get('/user/:user', (Request request) {
      final user = request.rawPathParameters[#user]!;
      return Response.ok(body: Body.fromString(user));
    })
    ..get('/bench/plaintext', (_) => Response.ok(
          body: Body.fromString('Hello, World!', mimeType: MimeType.plainText),
        ))
    ..post('/bench/json', (Request request) async {
      final body = await request.readAsString();
      final decoded = jsonDecode(body);
      return Response.ok(
        body: Body.fromString(jsonEncode(decoded), mimeType: MimeType.json),
      );
    })
    ..get('/bench/query', (Request request) => Response.ok(
          body: Body.fromString(
            request.url.queryParameters['seed'] ?? '',
            mimeType: MimeType.plainText,
          ),
        ))
    ..get('/bench/path/:id', (Request request) {
      final id = request.rawPathParameters[#id]!;
      return Response.ok(
        body: Body.fromString(id, mimeType: MimeType.plainText),
      );
    })
    ..get('/bench/cached/plaintext', (_) => Response.ok(
          body: Body.fromString('Hello, World!', mimeType: MimeType.plainText),
        ))
    ..get('/bench/cached/query', (Request request) {
      final value = _cachedQueries[request.url.queryParameters['key']];
      if (value == null) return Response.notFound();
      return Response.ok(
        body: Body.fromString(value, mimeType: MimeType.plainText),
      );
    });

  await app.serveNative(
    address: InternetAddress.anyIPv4,
    port: 3000,
    noOfIsolates: Platform.numberOfProcessors,
  );
}
