from nameko.web.handlers import http

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}

class HttpService:
    name = "http_service"

    @http("GET", "/")
    def index(self, request):
        return ""

    @http("GET", "/user/<int:id>")
    def get_user(self, request, id):
        return str(id)

    @http("POST", "/user")
    def do_post(self, request):
        return ""

    @http("GET", "/bench/plaintext")
    def plaintext(self, request):
        return TEXT

    @http("POST", "/bench/json")
    def json_echo(self, request):
        return request.get_data()

    @http("GET", "/bench/query")
    def query(self, request):
        return request.args.get("seed", "")

    @http("GET", "/bench/path/<id>")
    def path_param(self, request, id):
        return str(id)

    @http("GET", "/bench/cached/plaintext")
    def cached_plaintext(self, request):
        return TEXT

    @http("GET", "/bench/cached/query")
    def cached_query(self, request):
        return CACHE.get(request.args.get("key", ""), "")
