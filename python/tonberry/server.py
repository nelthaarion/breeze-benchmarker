from tonberry import create_app, expose
from tonberry.content_types import TextPlain
CACHED_TEXT="Hello, World!"
CACHED_QUERIES={"abcdefgh":"abcdefgh","ijklmnop":"ijklmnop","qrstuvwx":"qrstuvwx"}
class Root:
 @expose.get
 async def index(self)->TextPlain: return ""
 @expose.post
 async def user(self)->TextPlain: return ""
 @expose.get
 async def user(self,user_id:int)->TextPlain: return user_id
 @expose.get
 async def plaintext(self)->TextPlain: return CACHED_TEXT
 @expose.post
 async def json(self)->TextPlain: return ""
 @expose.get
 async def query(self,seed:str="")->TextPlain: return seed
 @expose.get
 async def path(self,id:str)->TextPlain: return id
 @expose.get
 async def cached_plaintext(self)->TextPlain: return CACHED_TEXT
 @expose.get
 async def cached_query(self,key:str="")->TextPlain: return CACHED_QUERIES.get(key,"")
app=create_app(root=Root)
