# frozen_string_literal: true

require 'json'
require 'fileutils'

module BenchmarkJSONExport
  SCENARIOS = %w[plaintext json query path-param cached-plaintext cached-query].freeze
  CONCURRENCIES = %w[128 256 512].freeze

  module_function

  def read_json(path)
    return nil unless File.file?(path)

    JSON.parse(File.read(path))
  rescue JSON::ParserError => e
    warn "#{path}: invalid JSON (#{e.message})"
    nil
  end

  def numeric(value)
    Float(value) unless value.nil?
  rescue ArgumentError, TypeError
    nil
  end

  def errors(data)
    source = data.fetch('errors', {})
    {
      connect: numeric(source['connect']) || 0,
      read: numeric(source['read']) || 0,
      write: numeric(source['write']) || 0,
      http: numeric(source['non_2xx_3xx']) || 0,
      timeout: numeric(source['timeout']) || 0
    }
  end

  def record(language, framework, scenario, concurrency, root)
    base = File.join(root, '.results', concurrency)
    measurement = read_json(File.join(base, "#{scenario}.json"))
    energy = read_json(File.join(base, 'powerjoular', scenario, 'powerjoular.json'))

    latency = measurement && measurement['latency_us']
    request_count = measurement && numeric(measurement['requests'])
    rate = measurement && numeric(measurement['achieved_rate'])
    required = measurement && latency.is_a?(Hash) && request_count && rate &&
               numeric(latency['mean']) && numeric(latency['p50']) &&
               numeric(latency['p90']) && numeric(latency['p99'])

    item = {
      language: language,
      framework: framework,
      scenario: scenario,
      concurrency: concurrency.to_i,
      connections: concurrency.to_i,
      valid: !!required,
      errors: measurement ? errors(measurement) : nil
    }

    if required
      item[:requests] = request_count
      item[:duration_s] = numeric(measurement['duration_s'])
      item[:rps] = {
        average: rate,
        end: numeric(measurement['intervals']&.last&.fetch('achieved_rate', nil)) || rate
      }
      item[:latency_us] = %w[min mean stdev p50 p75 p90 p99 p99_9 p99_99].each_with_object({}) do |key, out|
        value = numeric(latency[key])
        out[key] = value unless value.nil?
      end
      item[:valid] = false if item[:errors].values.sum.positive?
      item[:invalid_reason] = 'HTTP/socket errors were reported' unless item[:valid]
    else
      item[:invalid_reason] = measurement ? 'measurement is missing required throughput/latency fields' : 'measurement file is missing'
    end

    if energy
      process_j = numeric(energy['process_energy_joules'])
      process_w = numeric(energy['process_average_watts'])
      system_j = numeric(energy['system_cpu_energy_joules'])
      system_w = numeric(energy['system_cpu_average_watts'])
      item[:process_energy] = { joules: process_j, watts: process_w, estimated: energy['process_energy_is_estimated'] } if process_j && process_w
      item[:system_cpu_energy] = { joules: system_j, watts: system_w, estimated: energy['system_energy_is_estimated'] } if system_j && system_w
    end

    item
  end

  def write_atomic(path, data)
    FileUtils.mkdir_p(File.dirname(path))
    tmp = "#{path}.tmp.#{$$}"
    File.write(tmp, JSON.pretty_generate(data) + "\n")
    File.rename(tmp, path)
  ensure
    File.delete(tmp) if tmp && File.exist?(tmp)
  end

  def upsert(records, item, keys)
    index = records.index { |old| keys.all? { |key| old[key.to_s] == item[key] } }
    index ? records[index] = item : records << item
  end
end

task :export_json do
  global_path = File.join('.results', 'benchmark-results.json')
  global = BenchmarkJSONExport.read_json(global_path) || { 'schema_version' => 1, 'results' => [] }
  global['results'] ||= []

  Dir.glob('*/*/config.yaml').sort.each do |config|
    language, framework = config.split('/')
    root = File.join(language, framework)
    framework_path = File.join(root, '.results', 'benchmark-results.json')
    local = BenchmarkJSONExport.read_json(framework_path) || { 'schema_version' => 1, 'language' => language, 'framework' => framework, 'results' => [] }
    local['results'] ||= []

    BenchmarkJSONExport::CONCURRENCIES.each do |concurrency|
      BenchmarkJSONExport::SCENARIOS.each do |scenario|
        item = BenchmarkJSONExport.record(language, framework, scenario, concurrency, root)
        BenchmarkJSONExport.upsert(local['results'], item, %w[scenario concurrency])
        BenchmarkJSONExport.upsert(global['results'], item, %w[language framework scenario concurrency])
      end
    end

    BenchmarkJSONExport.write_atomic(framework_path, local)
  end

  BenchmarkJSONExport.write_atomic(global_path, global)
  puts "Wrote per-framework JSON and #{global_path}; missing/invalid runs are explicitly marked valid=false."
end
