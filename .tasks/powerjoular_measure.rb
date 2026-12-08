# frozen_string_literal: true

# Measure a single workload with PowerJoular on the host. Docker's PID namespace
# is deliberately not used for the monitor: PowerJoular needs host RAPL access.
require_relative 'powerjoular_csv'
require 'fileutils'
require 'json'
require 'open3'
require 'optparse'
require 'shellwords'
require 'time'

options = {}
OptionParser.new do |opts|
  opts.on('--cid-file PATH') { |value| options[:cid_file] = value }
  opts.on('--out DIR') { |value| options[:out] = value }
end.order!
command = ARGV
raise 'usage: powerjoular_measure.rb --cid-file CID --out DIR -- COMMAND...' unless options[:cid_file] && options[:out] && !command.empty?

def capture!(*args)
  stdout, stderr, status = Open3.capture3(*args)
  raise "#{args.shelljoin} failed (#{status.exitstatus}): #{stderr.strip}" unless status.success?
  stdout
end

def host_processes(container_id)
  output = capture!('docker', 'top', container_id, '-eo', 'pid,comm')
  output.lines.filter_map do |line|
    fields = line.strip.split(/\s+/, 2)
    next unless fields.length == 2 && fields[0].match?(/\A\d+\z/)

    pid = fields[0].to_i
    comm = File.basename(fields[1].strip)
    next if %w[sh bash dash ash zsh tini docker-init init sleep pause s6-svscan s6-supervise].include?(comm.downcase)

    { pid: pid, comm: comm }
  end.uniq { |entry| entry[:pid] }
end

def sudo_prefix
  Process.uid.zero? ? [] : ['sudo']
end

cid = File.read(options[:cid_file]).strip
raise 'framework container ID is empty' if cid.empty?
raise 'framework container is not running' unless capture!('docker', 'inspect', '--format', '{{.State.Running}}', cid).strip == 'true'
raise 'PowerJoular is not installed on the host (install PowerJoular 2.0.0)' unless system('sh', '-c', 'command -v powerjoular >/dev/null 2>&1')
raise 'PowerJoular requires an x86_64 host for the configured RAPL setup' unless RUBY_PLATFORM.include?('x86_64')

processes = host_processes(cid)
raise 'No application process found in the running framework container' if processes.empty?

out_dir = File.expand_path(options[:out])
FileUtils.mkdir_p(File.dirname(out_dir))
if File.exist?(out_dir)
  archive = File.join(File.dirname(out_dir), 'archive', Time.now.utc.strftime('%Y%m%dT%H%M%S.%6NZ'), File.basename(out_dir))
  FileUtils.mkdir_p(File.dirname(archive))
  FileUtils.mv(out_dir, archive)
end
FileUtils.mkdir_p(out_dir)

# The first non-wrapper process is the container's application entry process.
# Monitoring one PID avoids double-counting worker processes; PowerJoular's
# process value is an attribution of CPU package power, not a direct RAPL rail.
target = processes.first
system_csv = File.join(out_dir, 'system.csv')
log_file = File.join(out_dir, 'powerjoular.log')
argv = sudo_prefix + ['powerjoular', '-p', target[:pid].to_s, '-f', system_csv]

monitor_pid = nil
monitor_started = Process.clock_gettime(Process::CLOCK_MONOTONIC)
begin
  File.open(log_file, 'w') do |log|
    monitor_pid = Process.spawn(*argv, out: log, err: log, pgroup: true)
  end

  # Wait for the first sample and fail early if sudo/PowerJoular cannot start.
  deadline = Process.clock_gettime(Process::CLOCK_MONOTONIC) + 12
  until File.file?(system_csv) && File.size?(system_csv).to_i.positive?
    waited = Process.waitpid(monitor_pid, Process::WNOHANG)
    raise "PowerJoular exited before producing data; see #{log_file}" if waited
    raise "PowerJoular did not produce its first sample; see #{log_file}" if Process.clock_gettime(Process::CLOCK_MONOTONIC) > deadline
    sleep 0.2
  end

  # Allow a full sampling boundary before the load starts.
  sleep 1.1
  benchmark_started_at = Time.now.to_f
  unless system(*command)
    raise "Benchmark command failed with exit status #{$?.exitstatus || 1}"
  end
  benchmark_finished_at = Time.now.to_f
ensure
  if monitor_pid
    begin
      Process.kill('INT', -monitor_pid)
    rescue Errno::ESRCH
      nil
    end
    begin
      Process.waitpid(monitor_pid)
    rescue Errno::ECHILD
      nil
    end
  end
end

monitor_finished = Process.clock_gettime(Process::CLOCK_MONOTONIC)
process_csv = "#{File.basename(system_csv, '.csv')}-#{target[:pid]}.csv"
process_csv = File.join(out_dir, process_csv)
system_measurement = PowerJoularCSV.measurement(system_csv, process: false, from: benchmark_started_at, to: benchmark_finished_at)
gpu_measurement = PowerJoularCSV.measurement(system_csv, process: false, from: benchmark_started_at, to: benchmark_finished_at, column: 'GPU Power')
process_measurement = PowerJoularCSV.measurement(process_csv, process: true, from: benchmark_started_at, to: benchmark_finished_at)

raise 'PowerJoular system CSV has fewer than two valid samples' unless system_measurement
raise 'PowerJoular process CSV has fewer than two valid samples' unless process_measurement
raise 'PowerJoular process CSV contains no attributable CPU energy' unless process_measurement[:energy_joules].positive?

result = {
  source: 'powerjoular-2.0.0-host',
  hardware_source: 'Intel_RAPL_CPU_package',
  process_attribution: 'PowerJoular_process_CPU_usage_share',
  process_attribution_is_estimated: true,
  process_energy_is_estimated: true,
  system_energy_is_estimated: false,
  process: target,
  process_pid: target[:pid],
  process_energy_joules: process_measurement[:energy_joules].round(6),
  process_average_watts: process_measurement[:average_watts].round(6),
  process_samples: process_measurement[:samples],
  process_measurement_seconds: process_measurement[:duration_seconds].round(3),
  system_cpu_energy_joules: system_measurement[:energy_joules].round(6),
  system_cpu_average_watts: system_measurement[:average_watts].round(6),
  system_gpu_energy_joules: gpu_measurement && gpu_measurement[:energy_joules].round(6),
  system_gpu_average_watts: gpu_measurement && gpu_measurement[:average_watts].round(6),
  system_gpu_samples: gpu_measurement && gpu_measurement[:samples],
  system_gpu_energy_is_estimated: false,
  system_samples: system_measurement[:samples],
  system_measurement_seconds: system_measurement[:duration_seconds].round(3),
  benchmark_wall_seconds: (benchmark_finished_at - benchmark_started_at).round(3),
  monitor_wall_seconds: (monitor_finished - monitor_started).round(3),
  valid: true
}
File.write(File.join(out_dir, 'powerjoular.json'), JSON.pretty_generate(result) + "\n")
