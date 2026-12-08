from micropie import App

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}

class Root(App):
    async def index(self):
        return ""

    async def user(self, user_id=""):
        return user_id

    async def plaintext(self):
        return TEXT

    async def json(self):
        return '{"ok":true}'

    async def query(self, seed=""):
        return seed

    async def path(self, id=""):
        return id

    async def cached_plaintext(self):
        return TEXT

    async def cached_query(self, key=""):
        return CACHE.get(key, "")

app = Root()
