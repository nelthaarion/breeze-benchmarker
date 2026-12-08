import cherrypy

IS_STANDALONE = __name__ == "__main__"
CACHED_TEXT = b"Hello, World!"
CACHED_QUERIES = {"abcdefgh": b"abcdefgh", "ijklmnop": b"ijklmnop", "qrstuvwx": b"qrstuvwx"}

@cherrypy.expose
class BenchAPI:
    def plaintext(self):
        return CACHED_TEXT

    def json(self):
        cherrypy.response.headers["Content-Type"] = "application/json"
        return cherrypy.request.body.read()

    def query(self, seed=""):
        return seed

    def path(self, id):
        return id

    def cached(self, endpoint=None, key=None):
        if endpoint == "plaintext":
            return CACHED_TEXT
        if endpoint == "query":
            value = CACHED_QUERIES.get(key)
            if value is None:
                raise cherrypy.HTTPError(404)
            return value
        raise cherrypy.HTTPError(404)

class WebRoot:
    @cherrypy.expose
    def index(self):
        return ""

    @cherrypy.expose
    def user(self, user_id=None):
        return user_id if user_id is not None else ""

    bench = BenchAPI()

global_config = {"environment": "production" if IS_STANDALONE else "embedded"}
cherrypy.config.update(global_config)
if not IS_STANDALONE:
    cherrypy.server.unsubscribe()
    cherrypy.engine.start()
app = cherrypy.tree.mount(WebRoot(), "")
IS_STANDALONE and cherrypy.quickstart(app)
