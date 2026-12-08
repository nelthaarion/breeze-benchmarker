require 'sinatra'

TEXT = 'Hello, World!'
CACHE = {'abcdefgh' => 'abcdefgh'}

set :logging, false
set :environment, :production

get '/' do
  ''
end

get '/user/:id' do
  params[:id].to_s
end

post '/user' do
  ''
end

get '/bench/plaintext' do
  content_type 'text/plain'
  TEXT
end

post '/bench/json' do
  content_type 'application/json'
  request.body.read
end

get '/bench/query' do
  params[:seed].to_s
end

get '/bench/path/:id' do
  params[:id].to_s
end

get '/bench/cached/plaintext' do
  content_type 'text/plain'
  TEXT
end

get '/bench/cached/query' do
  CACHE.fetch(params[:key].to_s, '')
end
