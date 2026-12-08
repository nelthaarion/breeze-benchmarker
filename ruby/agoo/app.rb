require 'agoo'
require 'uri'

Agoo::Log.configure(dir: '', console: true, classic: true, colorize: true,
  states: { INFO: false, DEBUG: false, connect: false, request: false, response: false, eval: false, push: false })
worker_count = [`nproc`.to_i, 1].max
Agoo::Server.init(3000, '.', thread_count: 0, worker_count:, poll_timeout: 0.1)

TEXT = 'Hello, World!'
CACHE = { 'abcdefgh' => 'abcdefgh' }

class Empty
  def self.call(_req); [200, {}, []]; end
  def static?; true; end
end
class Reflect
  def self.call(req); [200, {}, [req['PATH_INFO'][6..]]]; end
end
class Post
  def self.call(_req); [200, {}, []]; end
end
class Bench
  def self.call(req)
    path, method = req['PATH_INFO'], req['REQUEST_METHOD']
    query = URI.decode_www_form(req['QUERY_STRING'].to_s).to_h
    case [method, path]
    when ['GET', '/bench/plaintext'], ['GET', '/bench/cached/plaintext']
      [200, {'content-type'=>'text/plain'}, [TEXT]]
    when ['POST', '/bench/json']
      [200, {'content-type'=>'application/json'}, [req['rack.input'].read]]
    when ['GET', '/bench/query']
      [200, {}, [query.fetch('seed', '')]]
    when ['GET', '/bench/cached/query']
      [200, {}, [CACHE.fetch(query.fetch('key', ''), '')]]
    else
      if method == 'GET' && path.start_with?('/bench/path/')
        [200, {}, [path.delete_prefix('/bench/path/')]]
      else
        [404, {}, []]
      end
    end
  end
end

Agoo::Server.handle(:GET, '/', Empty)
Agoo::Server.handle(:GET, '/user/*', Reflect)
Agoo::Server.handle(:POST, '/user', Post)
Agoo::Server.handle(:GET, '/bench/*', Bench)
Agoo::Server.handle(:POST, '/bench/*', Bench)
Agoo::Server.start
