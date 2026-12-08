require 'camping'
require 'uri'

Camping.goes :App

module App
  module Controllers
    class Index < R '/'
      def get; ''; end
    end
    class User < R '/user/(\\d+)'
      def get(id); id; end
    end
    class Creator < R '/user'
      def post; ''; end
    end
    class BenchPlaintext < R '/bench/plaintext'
      def get; 'Hello, World!'; end
    end
    class BenchJson < R '/bench/json'
      def post
        @request.body.read
      end
    end
    class BenchQuery < R '/bench/query'
      def get
        @input['seed'].to_s
      end
    end
    class BenchPath < R '/bench/path/(.+)'
      def get(id); id; end
    end
    class BenchCachedPlaintext < R '/bench/cached/plaintext'
      def get; 'Hello, World!'; end
    end
    class BenchCachedQuery < R '/bench/cached/query'
      def get
        @input['key'] == 'abcdefgh' ? 'abcdefgh' : ''
      end
    end
  end
end
