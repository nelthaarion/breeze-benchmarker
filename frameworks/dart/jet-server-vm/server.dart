import 'dart:convert';
import 'dart:io' show Platform;
import 'dart:isolate' show Isolate;
import 'dart:typed_data' show Uint8List;

import 'package:jet_server/jet_server.dart'
    show HttpRequest, JetServer, ParsedRequest;

Uint8List _reply(String status, String type, String extra, String body) {
  final bytes = utf8.encode(body);
  final head =
      'HTTP/1.1 $status\r\nContent-Type: $type\r\n$extra'
      'Content-Length: ${bytes.length}\r\nConnection: keep-alive\r\n\r\n';
  return Uint8List.fromList([...latin1.encode(head), ...bytes]);
}

Uint8List _json(String body, [String extra = '']) =>
    _reply('200 OK', 'application/json', extra, body);

Map<String, String> _query(String q) {
  final out = <String, String>{};
  if (q.isEmpty) return out;
  for (final pair in q.split('&')) {
    final i = pair.indexOf('=');
    if (i > 0)
      out[Uri.decodeQueryComponent(pair.substring(0, i))] =
          Uri.decodeQueryComponent(pair.substring(i + 1));
  }
  return out;
}

int _int(String? v) => int.tryParse(v ?? '') ?? 0;

Uint8List handleRequest(HttpRequest req) {
  final method = latin1.decode(
    req.buffer.sublist(req.method.start, req.method.start + req.method.len),
  );
  final target = latin1.decode(
    req.buffer.sublist(req.path.start, req.path.start + req.path.len),
  );
  final qi = target.indexOf('?');
  final path = qi < 0 ? target : target.substring(0, qi);
  final q = qi < 0 ? '' : target.substring(qi + 1);
  String header(String name) {
    final slice = req.header(name);
    return latin1.decode(
      req.buffer.sublist(slice.start, slice.start + slice.len),
    );
  }

  if (method == 'GET') {
    switch (path) {
      case '/plaintext':
        return _reply(
          '200 OK',
          'text/plain; charset=utf-8',
          '',
          'Hello, World!',
        );
      case '/json':
        return _json(jsonEncode({'message': 'Hello, World!'}));
      case '/query':
        final p = _query(q);
        return _json(
          jsonEncode({'name': p['name'] ?? '', 'age': _int(p['age'])}),
        );
      case '/headers':
        final id = header('x-bench-id');
        return _json(
          jsonEncode({'id': id, 'name': header('x-bench-name')}),
          'X-Echo-Id: $id\r\n',
        );
    }
    if (path.startsWith('/route/') &&
        path.length > 7 &&
        !path.substring(7).contains('/')) {
      return _json(jsonEncode({'id': _int(path.substring(7))}));
    }
  } else if (method == 'POST' && path == '/json') {
    try {
      final parsed = req as ParsedRequest;
      final body = utf8.decode(
        Uint8List.sublistView(
          req.buffer,
          parsed.headerEnd,
          parsed.headerEnd + parsed.contentLength,
        ),
      );
      final m = jsonDecode(body) as Map<String, dynamic>;
      final values = (m['values'] as List).cast<num>();
      var sum = 0;
      for (final v in values) {
        sum += v.toInt();
      }
      return _json(
        jsonEncode({'name': m['name'], 'count': values.length, 'sum': sum}),
      );
    } catch (_) {
      return _reply('400 Bad Request', 'text/plain', '', '');
    }
  }
  return _reply('404 Not Found', 'text/plain', '', '');
}

void main() {
  for (var i = 0; i < Platform.numberOfProcessors - 1; i++) {
    Isolate.spawn((_) => startServer(), null);
  }
  startServer();
}

void startServer() {
  final port = int.tryParse(Platform.environment['PORT'] ?? '') ?? 8080;
  JetServer(handler: handleRequest, port: port, reusePort: true).serve();
}
