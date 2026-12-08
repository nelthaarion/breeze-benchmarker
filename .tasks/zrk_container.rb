# frozen_string_literal: true

# Run the host-installed zrk binary in an isolated Docker container. The binary
# is copied into a tiny local image; benchmark scripts/results are bind-mounted.
require 'fileutils'
require 'open3'
require 'shellwords'
require 'tmpdir'

args = ARGV.dup
cpus = nil
if args[0] == '--cpus'
  cpus = args[1]
  args.shift(2)
end
raise 'usage: zrk_container.rb [--cpus LIST] -- zrk zrk-arguments...' unless args.shift == '--' && args.shift == 'zrk' && !args.empty?

def capture!(*argv)
  out, err, status = Open3.capture3(*argv)
  raise "#{argv.shelljoin} failed: #{err.strip}" unless status.success?
  out
end

binary = capture!('sh', '-c', 'command -v zrk').strip
raise 'zrk binary was not found on the host PATH' if binary.empty?
version = capture!(binary, '--version').strip
tag = "web-frameworks-zrk:#{version.split.last.gsub(/[^a-zA-Z0-9_.-]/, '_')}"

unless system('docker', 'image', 'inspect', tag, out: File::NULL, err: File::NULL)
  Dir.mktmpdir('wf-zrk-image-') do |context|
    FileUtils.cp(binary, File.join(context, 'zrk'))
    File.write(File.join(context, 'Dockerfile'), <<~DOCKER)
      FROM debian:trixie-slim
      COPY zrk /usr/local/bin/zrk
      RUN apt-get update && apt-get install -y --no-install-recommends libgcc-s1 libstdc++6 ca-certificates && rm -rf /var/lib/apt/lists/* && chmod 0755 /usr/local/bin/zrk
      ENTRYPOINT ["/usr/local/bin/zrk"]
    DOCKER
    capture!('docker', 'build', '-t', tag, context)
  end
end

repo = Dir.pwd
docker = ['docker', 'run', '--rm', '--network', 'host']
docker += ["--cpuset-cpus=#{cpus}"] if cpus && !cpus.empty?
docker += ['--mount', "type=bind,source=#{repo},target=/workspace", '--workdir', '/workspace', tag]
exec(*docker, *args)
