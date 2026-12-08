require "yaml"
require "json"
require_relative "support/http_helpers"
require_relative "support/selection"

class DedicatedWorkloadContract
  include HttpHelpers

  EXPECTED_ROUTES = {
    "plaintext" => "GET:/bench/plaintext",
    "json" => "POST:/bench/json",
    "query" => "GET:/bench/query?seed=abcdefgh",
    "path-param" => "GET:/bench/path/00000042",
    "cached-plaintext" => "GET:/bench/cached/plaintext",
    "cached-query" => "GET:/bench/cached/query?key=abcdefgh"
  }.freeze

  def initialize
    @language = ENV.fetch("LANGUAGE")
    @framework = ENV.fetch("FRAMEWORK")
    @version = ContractSelection.version(language: @language, framework: @framework)
    @config = YAML.safe_load_file(File.join(HttpHelpers::ROOT, @language, @framework, "config.yaml"))
  end

  def run
    routes = @config.dig("benchmark", "compatibility_workloads", @version) || {}
    unless EXPECTED_ROUTES.all? { |name, route| routes[name] == route }
      puts "[bench-workloads] #{@language}/#{@framework}: no dedicated six-route override; skipped"
      return
    end

    verify_text("plaintext", "/bench/plaintext", "Hello, World!")
    verify_json
    verify_text("query", "/bench/query?seed=ijklmnop", "ijklmnop")
    verify_text("path-param", "/bench/path/12345678", "12345678")
    verify_text("cached-plaintext", "/bench/cached/plaintext", "Hello, World!")
    verify_text("cached-query", "/bench/cached/query?key=ijklmnop", "ijklmnop")
    verify_cache_miss
    puts "[bench-workloads] #{@language}/#{@framework}: all six dedicated workloads passed"
  end

  private

  def verify_text(name, path, expected)
    response = send_request("GET", path, headers: { "Accept-Encoding" => "identity" })
    assert_status(name, response, 200)
    assert_body(name, response, expected)
    assert_type(name, response, "text/plain")
    assert_uncompressed(name, response)
  end

  def verify_json
    body = JSON.generate("marker" => "six-workload-check", "items" => [{ "id" => 7 }, { "id" => 11 }])
    response = send_request(
      "POST", "/bench/json", body: body, content_type: "application/json",
      headers: { "Accept-Encoding" => "identity" }
    )
    assert_status("json", response, 200)
    actual = JSON.parse(response.body.to_s)
    expected = JSON.parse(body)
    raise "[bench-workloads] json: expected #{expected.inspect}, got #{actual.inspect}" unless actual == expected
    assert_type("json", response, "application/json")
    assert_uncompressed("json", response)
  end

  def verify_cache_miss
    response = send_request("GET", "/bench/cached/query?key=missing", headers: { "Accept-Encoding" => "identity" })
    assert_status("cached-query miss", response, 404)
    assert_body("cached-query miss", response, "")
    assert_uncompressed("cached-query miss", response)
  end

  def assert_status(name, response, expected)
    actual = response.code.to_i
    raise "[bench-workloads] #{name}: expected HTTP #{expected}, got #{actual}: #{response.body.to_s.byteslice(0, 300)}" unless actual == expected
  end

  def assert_body(name, response, expected)
    actual = response.body.to_s
    raise "[bench-workloads] #{name}: expected body #{expected.inspect}, got #{actual.inspect}" unless actual == expected
  end

  def assert_type(name, response, expected)
    actual = response.content_type
    raise "[bench-workloads] #{name}: expected Content-Type #{expected}, got #{actual.inspect}" unless actual == expected
  end

  def assert_uncompressed(name, response)
    encoding = response["Content-Encoding"]
    raise "[bench-workloads] #{name}: unexpected Content-Encoding #{encoding.inspect}" if encoding
  end
end

DedicatedWorkloadContract.new.run
