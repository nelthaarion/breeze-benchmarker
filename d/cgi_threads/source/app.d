import arsd.cgi;
import std.algorithm: startsWith;
import std.string: indexOf;

private immutable string[string] cachedQueries = [
    "abcdefgh": "abcdefgh",
    "ijklmnop": "ijklmnop",
    "qrstuvwx": "qrstuvwx"
];

void handler(Cgi cgi) {
    cgi.setResponseContentType("text/plain");

    if (cgi.requestMethod == Cgi.RequestMethod.POST) {
        if (cgi.pathInfo == "/bench/json") {
            cgi.setResponseContentType("application/json");
            cgi.write(cgi.postBody, true);
            return;
        }
        if (cgi.pathInfo == "/user") {
            cgi.write("", true);
            return;
        }
        cgi.setResponseStatus("404 Not Found");
        cgi.write("", true);
        return;
    }

    if (cgi.requestMethod != Cgi.RequestMethod.GET) {
        cgi.setResponseStatus("404 Not Found");
        cgi.write("", true);
        return;
    }

    switch (cgi.pathInfo) {
        case "/":
            cgi.write("", true);
            return;
        case "/bench/plaintext":
        case "/bench/cached/plaintext":
            cgi.write("Hello, World!", true);
            return;
        case "/bench/query":
            auto seed = "seed" in cgi.get;
            cgi.write(seed is null ? "" : *seed, true);
            return;
        case "/bench/cached/query":
            auto key = "key" in cgi.get;
            if (key is null) {
                cgi.setResponseStatus("404 Not Found");
                cgi.write("", true);
                return;
            }
            auto value = *key in cachedQueries;
            if (value is null) {
                cgi.setResponseStatus("404 Not Found");
                cgi.write("", true);
            } else {
                cgi.write(*value, true);
            }
            return;
        default:
            if (cgi.pathInfo.startsWith("/user/")) {
                cgi.write(cgi.pathInfo[6 .. $], true);
                return;
            }
            if (cgi.pathInfo.startsWith("/bench/path/")) {
                auto id = cgi.pathInfo["/bench/path/".length .. $];
                if (id.length > 0 && indexOf(id, '/') == -1) {
                    cgi.write(id, true);
                    return;
                }
            }
            cgi.setResponseStatus("404 Not Found");
            cgi.write("", true);
            return;
    }
}

void main() {
    auto server = RequestServer(3000);
    server.serve!handler();
}
