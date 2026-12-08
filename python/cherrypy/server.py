import cherrypy

IS_STANDALONE = __name__ == "__main__"
CACHED_TEXT = b"Hello, World!"
CACHED_QUERIES = {"abcdefgh": b"abcdefgh", "ijklmnop": b"ijklmnop", "qrstuvwx": b"qrstuvwx"}

class WebRoot:
    @cherrypy.expose
    def index(self):
        return ""

    @cherrypy.expose
    def user(self, user_id=None):
        if user_id is not None:
            return user_id
        return ""

    @cherrypy.expose
    def plaintext(self):
        return CACHED_TEXT

    @cherrypy.expose
    def json(self):
        cherrypy.response.headers["Content-Type"] = "application/json"
        return cherrypy.request.body.read()

    @cherrypy.expose
    def query(self, seed=""):
        return seed

    @cherrypy.expose
    def path(self, id):
        return id

    @cherrypy.expose
    def cached(self, endpoint=None, key=None):
        if endpoint == "plaintext":
            return CACHED_TEXT
        if endpoint == "query":
            value = CACHED_QUERIES.get(key)
            if value is None:
                raise cherrypy.HTTPError(404)
            return value
        raise cherrypy.HTTPError(404)

global_config = {"environment": "production" if IS_STANDALONE else "embedded"}
config = {"/user": {"request.dispatch": cherrypy.dispatch.MethodDispatcher()}}
cherrypy.config.update(global_config)
if not IS_STANDALONE:
    cherrypy.server.unsubscribe()
    cherrypy.engine.start()
app = cherrypy.tree.mount(WebRoot(), "", config)
IS_STANDALONE and cherrypy.quickstart(app)
