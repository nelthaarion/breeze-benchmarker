require 'yaml'
require_relative '../.tasks/workloads'

RSpec.describe BenchmarkWorkloads do
  let(:config) { YAML.safe_load_file(File.expand_path('../config.yaml', __dir__)) }
  let(:compatibility) { config.dig('benchmark', 'compatibility_workloads') }

  it 'selects the v2 routes when v2 is the default' do
    expect(described_class.routes).to eq(described_class::V2_ROUTES)
    expect(described_class.routes(specs: 'v2')).to eq(described_class::V2_ROUTES)
  end

  it 'preserves the legacy v1 route set when explicitly selected' do
    expect(described_class.routes(specs: 'v1')).to eq(described_class::V1_ROUTES)
  end

  it 'defines all six v2 compatibility workload names in the global config' do
    expect(compatibility.fetch('v2').keys).to eq(%w[plaintext json query path-param cached-plaintext cached-query])
    expect(compatibility.fetch('v2').values).to eq([
      'GET:/', 'POST:/deserialization', 'GET:/serialization?seed=abcdefgh',
      'GET:/user/00000042', 'GET:/', 'GET:/serialization?seed=abcdefgh'
    ])
  end

  it 'marks v1 JSON and query equivalents unavailable instead of inventing routes' do
    expect(compatibility.fetch('v1').keys).to eq(%w[plaintext json query path-param cached-plaintext cached-query])
    expect(compatibility.fetch('v1').values_at('json', 'query', 'cached-query')).to all(be_nil)
  end

  it 'keeps the upstream v2 measured route set unchanged' do
    expect(described_class::V2_ROUTES).to eq([
      ['GET', '/user/00000042'], ['GET', '/serialization'],
      ['POST', '/deserialization'], ['POST', '/upload']
    ])
  end


  it 'provides the load script for the v1 POST /user workload' do
    request = described_class.request('POST', '/user', root: '.')
    script = request[:options][request[:options].index('--script') + 1]
    expect(script).to eq('./.load_scripts/user_post.lua')
    expect(File.file?(script)).to be(true)
  end

  it 'uses the serialization load script for query aliases' do
    request = described_class.request('GET', '/serialization?seed=abcdefgh', root: '.')
    expect(request[:options]).to include('--script', './.load_scripts/serialization.lua')
  end
end
