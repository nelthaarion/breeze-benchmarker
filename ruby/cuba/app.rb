require 'cuba'
require 'uri'

TEXT = 'Hello, World!'
CACHE = {'abcdefgh' => 'abcdefgh'}

Cuba.define do
  on get do
    on root do
      res.write ''
    end
    on 'user/:id' do |id|
      res.write id
    end
    on 'bench/plaintext' do
      res.write TEXT
    end
    on 'bench/query' do
      res.write params['seed'].to_s
    end
    on 'bench/path/:id' do |id|
      res.write id
    end
    on 'bench/cached/plaintext' do
      res.write TEXT
    end
    on 'bench/cached/query' do
      res.write CACHE.fetch(params['key'].to_s, '')
    end
  end
  on post do
    on 'user' do
      res.write ''
    end
    on 'bench/json' do
      res.headers['Content-Type'] = 'application/json'
      res.write req.body.read
    end
  end
end
