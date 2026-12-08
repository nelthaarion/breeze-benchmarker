# frozen_string_literal: true

require 'csv'

module PowerJoularCSV
  # Integrate timestamped watt samples over the benchmark's wall-clock window.
  # Process watts are attributed from CPU share; system watts are direct RAPL.
  def self.measurement(path, process:, from:, to:, column: 'CPU Power')
    return nil unless File.file?(path)

    rows = CSV.read(path, headers: true)
    headers = rows.headers.compact
    return nil unless headers.include?('Timestamp') && headers.include?(column)
    return nil if process && (!headers.include?('CPU Usage') || headers.include?('Total Power'))
    return nil if !process && !headers.include?('Total Power')

    samples = rows.filter_map do |row|
      timestamp = Float(row['Timestamp'], exception: false)
      watts = Float(row[column], exception: false)
      usage = Float(row['CPU Usage'], exception: false)
      next unless timestamp && watts && watts >= 0 && usage && usage >= 0
      next unless timestamp >= from - 2 && timestamp <= to + 2

      [timestamp, watts]
    end.sort_by(&:first).uniq { |sample| sample[0] }
    return nil if samples.length < 2

    energy = 0.0
    duration = 0.0
    samples.each_cons(2) do |left, right|
      t0, w0 = left
      t1, w1 = right
      dt = t1 - t0
      next unless dt.positive? && dt <= 5

      a = [t0, from].max
      b = [t1, to].min
      next unless b > a

      slope = (w1 - w0) / dt
      wa = w0 + slope * (a - t0)
      wb = w0 + slope * (b - t0)
      energy += ((wa + wb) / 2.0) * (b - a)
      duration += b - a
    end
    return nil unless duration >= 1.0

    { energy_joules: energy, duration_seconds: duration, average_watts: energy / duration,
      samples: samples.length, first_timestamp: samples.first[0], last_timestamp: samples.last[0] }
  rescue CSV::MalformedCSVError, Errno::ENOENT
    nil
  end
end
