# frozen_string_literal: true
require 'etc'
require 'uri'

Iodine.workers = Etc.nprocessors
TEXT = 'Hello, World!'
CACHE = {'abcdefgh' => 'abcdefgh'}

module Root
  def self.on_http(event)
    event.finish
  end
end

module Users
  def self.show(event)
    event.finish(event.path[1..])
  end
  def self.create(event)
    event.finish
  end
end

module Bench
  def self.on_http(event)
    path = event.path.to_s
    method = event.method.to_s.upcase
    query = URI.decode_www_form(event.query.to_s).to_h
    case [method, path]
    when ['GET', '/plaintext'], ['GET', '/cached/plaintext']
      event.finish(TEXT)
    when ['POST', '/json']
      event.finish(event.body.to_s)
    when ['GET', '/query']
      event.finish(query.fetch('seed', ''))
    when ['GET', '/cached/query']
      event.finish(CACHE.fetch(query.fetch('key', ''), ''))
    else
      if method == 'GET' && path.start_with?('/path/')
        event.finish(path.delete_prefix('/path/'))
      else
        event.finish
      end
    end
  end
end

neorack_resource Users
map '/user', Users
map '/bench', Bench
run Root
