import 'dart:convert';
import 'dart:io' show Platform;
import 'dart:isolate' show Isolate;
import 'dart:typed_data' show Uint8List;

import 'package:jet_server/jet_server.dart' show HttpRequest, JetServer;

Uint8List _reply(String status, String type, String extra, String body) {
  final bytes = utf8.encode(body);
  final head = 'HTTP/1.1 $status\r\nContent-Type: $type\r\n$extra'
      'Content-Length: ${bytes.length}\r\nConnection: keep-alive\r\n\r\n';
  return Uint8List.fromList([...latin1.encode(head), ...bytes]);
}

Uint8List _json(String body, [String extra = '']) => _reply('200 OK', 'application/json', extra, body);

Map<String, String> _query(String q) {
  final out = <String, String>{};
  if (q.isEmpty) return out;
  for (final pair in q.split('&')) {
    final i = pair.indexOf('=');
    if (i > 0) out[Uri.decodeQueryComponent(pair.substring(0, i))] = Uri.decodeQueryComponent(pair.substring(i + 1));
  }
  return out;
}

int _int(String? v) => int.tryParse(v ?? '') ?? 0;

Uint8List handleRequest(HttpRequest req) {
  final raw = latin1.decode(req.buffer);
  final split = raw.indexOf('\r\n\r\n');
  final head = split < 0 ? raw : raw.substring(0, split);
  final lines = head.split('\r\n');
  final first = lines.first.split(' ');
  if (first.length < 2) return _reply('400 Bad Request', 'text/plain', '', '');
  final method = first[0];
  final target = first[1];
  final qi = target.indexOf('?');
  final path = qi < 0 ? target : target.substring(0, qi);
  final q = qi < 0 ? '' : target.substring(qi + 1);
  String header(String name) {
    final n = name.toLowerCase();
    for (final l in lines.skip(1)) {
      final i = l.indexOf(':');
      if (i > 0 && l.substring(0, i).toLowerCase() == n) return l.substring(i + 1).trim();
    }
    return '';
  }

  if (method == 'GET') {
    switch (path) {
      case '/plaintext':
        return _reply('200 OK', 'text/plain; charset=utf-8', '', 'Hello, World!');
      case '/json':
        return _json(jsonEncode({'message': 'Hello, World!'}));
      case '/query':
        final p = _query(q);
        return _json(jsonEncode({'name': p['name'] ?? '', 'age': _int(p['age'])}));
      case '/headers':
        final id = header('x-bench-id');
        return _json(jsonEncode({'id': id, 'name': header('x-bench-name')}), 'X-Echo-Id: $id\r\n');
      case '/large-json':
        final p = _query(q);
        var n = _int(p['n']);
        final seed = _int(p['seed']);
        if (n < 0 || n > 1000000) n = 0;
        final sb = StringBuffer('[');
        for (var i = 0; i < n; i++) {
          if (i > 0) sb.write(',');
          sb.write('{"id":$i,"name":"item-$i","value":${seed + 2 * i},"tags":["a","b","c"]}');
        }
        sb.write(']');
        return _json(sb.toString());
    }
    if (path.startsWith('/route/') && path.length > 7 && !path.substring(7).contains('/')) {
      return _json(jsonEncode({'id': _int(path.substring(7))}));
    }
  } else if (method == 'POST' && path == '/json') {
    try {
      final body = split < 0 ? '' : utf8.decode(latin1.encode(raw.substring(split + 4)));
      final m = jsonDecode(body) as Map<String, dynamic>;
      final values = (m['values'] as List).cast<num>();
      var sum = 0;
      for (final v in values) {
        sum += v.toInt();
      }
      return _json(jsonEncode({'name': m['name'], 'count': values.length, 'sum': sum}));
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
