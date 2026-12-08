from jero import BaseApp, Endpoint, Struct

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}

class UserPath(Struct):
    id: str

class BenchPath(Struct):
    id: str

class Index(Endpoint, path="/"):
    async def get(self) -> str:
        return ""

class GetUser(Endpoint, path="/user/{id}"):
    async def get(self, path: UserPath) -> str:
        return path.id

class CreateUser(Endpoint, path="/user"):
    async def post(self) -> str:
        return ""

class Plaintext(Endpoint, path="/bench/plaintext"):
    async def get(self) -> str:
        return TEXT

class JsonEcho(Endpoint, path="/bench/json"):
    async def post(self) -> str:
        return '{"ok":true}'

class Query(Endpoint, path="/bench/query"):
    async def get(self, seed: str = "") -> str:
        return seed

class PathParam(Endpoint, path="/bench/path/{id}"):
    async def get(self, path: BenchPath) -> str:
        return path.id

class CachedPlaintext(Endpoint, path="/bench/cached/plaintext"):
    async def get(self) -> str:
        return TEXT

class CachedQuery(Endpoint, path="/bench/cached/query"):
    async def get(self, key: str = "") -> str:
        return CACHE.get(key, "")

class App(BaseApp):
    async def wire(self) -> None:
        for endpoint in (Index(), GetUser(), CreateUser(), Plaintext(), JsonEcho(), Query(), PathParam(), CachedPlaintext(), CachedQuery()):
            self._include_endpoint(endpoint)

app = App()
