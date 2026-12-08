require 'hanami/api'

TEXT = 'Hello, World!'
CACHE = {'abcdefgh' => 'abcdefgh'}

class App < Hanami::API
  get '/', to: ->(*) { [200, {}, ['']] }
  get '/user/:id' do
    params[:id]
  end
  post '/user' do
    ''
  end

  get '/bench/plaintext' do
    TEXT
  end
  post '/bench/json' do
    request.body.read
  end
  get '/bench/query' do
    params[:seed].to_s
  end
  get '/bench/path/:id' do
    params[:id]
  end
  get '/bench/cached/plaintext' do
    TEXT
  end
  get '/bench/cached/query' do
    CACHE.fetch(params[:key].to_s, '')
  end
end
