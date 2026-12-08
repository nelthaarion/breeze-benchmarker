require_relative 'support/http_helpers'
require_relative 'support/selection'

version = ContractSelection.version(language: ENV.fetch('LANGUAGE'), framework: ENV.fetch('FRAMEWORK'))

# Loading support and steps explicitly keeps the version directories independent.
args = ['bundle', 'exec', 'cucumber', '--publish-quiet',
        '--require', File.join(__dir__, 'support'),
        '--require', File.join(__dir__, 'step_definitions')]
success = system(*args, File.join(__dir__, version), *ARGV)
unless success
  status = $?
  exit(status&.exitstatus || 1)
end

# The upstream v1/v2 feature suites validate the official contract. This
# separate probe validates the optional six-route compatibility workload set.
load File.join(__dir__, 'bench_workloads.rb')
