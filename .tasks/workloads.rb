# frozen_string_literal: true

module BenchmarkWorkloads
  V1_ROUTES = [['GET', '/'], ['GET', '/user/00000042'], ['POST', '/user']].freeze
  # Keep the upstream v2 measurement routes unchanged. GET / and POST /user
  # remain correctness-only routes in the official v2 contract.
  V2_ROUTES = [
    ['GET', '/user/00000042'], ['GET', '/serialization'],
    ['POST', '/deserialization'], ['POST', '/upload']
  ].freeze

  ROUTES_BY_SCRIPT = {
    'default.lua' => [['GET', '/'], ['GET', '/user/00000042']],
    'json.lua' => [['POST', '/bench/json']],
    'path_param.lua' => [['GET', %r{\\A/bench/path/\\d{8}\\z}]],
    'user_post.lua' => [['POST', '/user']],
    'user_id.lua' => [['GET', %r{\A/user/[^/]+\z}]],
    'serialization.lua' => [['GET', '/serialization']],
    'deserialization.lua' => [['POST', '/deserialization']],
    'upload.lua' => [['POST', '/upload']]
  }.freeze

  def self.routes(specs: 'v2')
    specs.to_s == 'v1' ? V1_ROUTES : V2_ROUTES
  end

  def self.request(method, uri, root: Dir.pwd)
    path = uri.split('?', 2).first
    script = ROUTES_BY_SCRIPT.find do |_, routes|
      routes.any? { |route_method, route_path| method == route_method && route_path === path }
    end&.first || 'default.lua'

    options = ['--method', method, '--script', File.join(root, '.load_scripts', script)]
    { options: options, arguments: [root] }
  end
end
