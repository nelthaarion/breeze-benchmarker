require 'tempfile'
require_relative '../.tasks/powerjoular_csv'

RSpec.describe PowerJoularCSV do
  def with_csv(content)
    Tempfile.create(['powerjoular', '.csv']) do |file|
      file.write(content)
      file.flush
      yield file.path
    end
  end

  it 'integrates timestamped system CPU RAPL samples' do
    with_csv(<<~CSV) do |path|
      Timestamp,CPU Usage,Total Power,CPU Power,GPU Power
      100,0.5,50,40,10
      101,0.5,60,50,10
      103,0.5,70,60,10
    CSV
      result = described_class.measurement(path, process: false)
      expect(result[:energy_joules]).to eq(155.0)
      expect(result[:duration_seconds]).to eq(3.0)
      expect(result[:samples]).to eq(3)
    end
  end

  it 'integrates valid process samples and excludes unavailable negative readings' do
    with_csv(<<~CSV) do |path|
      Timestamp,CPU Usage,CPU Power
      100,0.1,10
      101,0.2,20
      102,0.0,-1
      103,0.3,30
    CSV
      result = described_class.measurement(path, process: true)
      expect(result[:energy_joules]).to eq(65.0)
      expect(result[:samples]).to eq(3)
    end
  end

  it 'does not treat a system CSV as a process-attribution CSV' do
    with_csv(<<~CSV) do |path|
      Timestamp,CPU Usage,Total Power,CPU Power,GPU Power
      100,0.5,50,40,10
      101,0.5,60,50,10
    CSV
      expect(described_class.measurement(path, process: true)).to be_nil
    end
  end

  it 'rejects fewer than two valid hardware samples' do
    with_csv(<<~CSV) do |path|
      Timestamp,CPU Usage,Total Power,CPU Power,GPU Power
      100,0.5,50,40,10
      101,0.5,50,-1,10
    CSV
      expect(described_class.measurement(path, process: false)).to be_nil
    end
  end
end
