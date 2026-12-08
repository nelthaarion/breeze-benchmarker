import 'dart:io';
import 'dart:isolate';

import 'package:spry/osrv.dart' show Server;
import 'package:spry/osrv/dart.dart' show serve;
import 'package:spry/spry.dart'
    show HttpMethod, Response, ResponseInit, Spry;

const _cachedQueries = <String, String>{
  'abcdefgh': 'abcdefgh',
  'ijklmnop': 'ijklmnop',
  'qrstuvwx': 'qrstuvwx',
};

final app = Spry(
  routes: {
    '/': {HttpMethod.get: (_) => Response(null)},
    '/user': {HttpMethod.post: (_) => Response(null)},
    '/user/:name': {
      HttpMethod.get: (event) => Response(event.params.required('name')),
    },
    '/bench/plaintext': {
      HttpMethod.get: (_) => Response(
            'Hello, World!',
            ResponseInit(headers: {'content-type': 'text/plain'}),
          ),
    },
    '/bench/json': {
      HttpMethod.post: (event) async => Response(
            await event.request.text(),
            ResponseInit(headers: {'content-type': 'application/json'}),
          ),
    },
    '/bench/query': {
      HttpMethod.get: (event) => Response(
            event.query.get('seed') ?? '',
            ResponseInit(headers: {'content-type': 'text/plain'}),
          ),
    },
    '/bench/path/:id': {
      HttpMethod.get: (event) => Response(
            event.params.required('id'),
            ResponseInit(headers: {'content-type': 'text/plain'}),
          ),
    },
    '/bench/cached/plaintext': {
      HttpMethod.get: (_) => Response(
            'Hello, World!',
            ResponseInit(headers: {'content-type': 'text/plain'}),
          ),
    },
    '/bench/cached/query': {
      HttpMethod.get: (event) {
        final value = _cachedQueries[event.query.get('key') ?? ''];
        if (value == null) return Response(null, ResponseInit(status: 404));
        return Response(
          value,
          ResponseInit(headers: {'content-type': 'text/plain'}),
        );
      },
    },
  },
);

Future<void> runServer([Object? _]) async {
  final runtime = await serve(
    Server(fetch: app.fetch),
    host: '0.0.0.0',
    port: 3000,
    shared: true,
  );

  await runtime.closed;
}

Future<void> main() async {
  for (int i = Platform.numberOfProcessors - 1; i > 0; i--) {
    await Isolate.spawn(runServer, null);
  }

  await runServer();
}
