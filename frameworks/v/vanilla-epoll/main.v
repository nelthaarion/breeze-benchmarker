module main

import vanilla.http_server

fn reply(status string, ctype string, extra string, body string) []u8 {
        return 'HTTP/1.1 ${status}\r\nContent-Type: ${ctype}\r\n${extra}Content-Length: ${body.len}\r\nConnection: keep-alive\r\n\r\n${body}'.bytes()
}

fn find_header(head string, name string) string {
        lname := name.to_lower()
        for line in head.split('\r\n') {
                idx := line.index(':') or { continue }
                if line[..idx].to_lower() == lname {
                        return line[idx + 1..].trim_space()
                }
        }
        return ''
}

fn handle_request(req_buffer []u8, client_conn_fd int, mut out []u8) ! {
        raw := req_buffer.bytestr()
        split := raw.index('\r\n\r\n') or { raw.len }
        head := raw[..split]
        body := if split + 4 <= raw.len { raw[split + 4..] } else { '' }
        line := head.all_before('\r\n').split(' ')
        if line.len < 2 {
                out << reply('400 Bad Request', 'text/plain', '', '')
                return
        }
        method := line[0]
        target := line[1]
        path := target.all_before('?')
        q := if target.contains('?') { target.all_after('?') } else { '' }
        json_ct := 'application/json'
        if method == 'GET' {
                match path {
                        '/plaintext' { out << reply('200 OK', 'text/plain; charset=utf-8', '', 'Hello, World!') }
                        '/json' { out << reply('200 OK', json_ct, '', message_json()) }
                        '/query' { out << reply('200 OK', json_ct, '', query_json(q)) }
                        '/cached-plaintext' { out << reply('200 OK', 'text/plain; charset=utf-8', '', cached_plaintext) }
                        '/cached-query' { out << reply('200 OK', json_ct, '', cached_query_json(q)) }
                        '/headers' {
                                id := find_header(head, 'X-Bench-Id')
                                out << reply('200 OK', json_ct, 'X-Echo-Id: ${id}\r\n', headers_json(id, find_header(head, 'X-Bench-Name')))
                        }
                        else {
                                if path.starts_with('/route/') && path.len > 7 && !path[7..].contains('/') {
                                        out << reply('200 OK', json_ct, '', route_json(path[7..]))
                                } else {
                                        out << reply('404 Not Found', 'text/plain', '', '')
                                }
                        }
                }
        } else if method == 'POST' && path == '/json' {
                if r := post_json(body) {
                        out << reply('200 OK', json_ct, '', r)
                } else {
                        out << reply('400 Bad Request', 'text/plain', '', '')
                }
        } else {
                out << reply('404 Not Found', 'text/plain', '', '')
        }
}

fn main() {
        mut server := http_server.new_server(http_server.ServerConfig{
                port:            port()
                request_handler: handle_request
        })!

        server.run()
}
