"""Benchmark controller endpoints."""
from masonite.request import Request
from masonite.controllers import Controller

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}

class UserController(Controller):
    def index(self):
        return ""

    def show(self, request: Request):
        return request.param("id")

    def create(self):
        return ""

    def plaintext(self):
        return TEXT

    def json_echo(self, request: Request):
        return request.get_content()

    def query(self, request: Request):
        return request.input("seed", "")

    def path(self, request: Request):
        return request.param("id")

    def cached_plaintext(self):
        return TEXT

    def cached_query(self, request: Request):
        return CACHE.get(request.input("key", ""), "")
