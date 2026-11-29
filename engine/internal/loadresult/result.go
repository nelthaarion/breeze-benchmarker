package loadresult

// Result carries one measurement from either the framework load generator or direct ORM driver. Latencies are in microseconds.
// They are coordinated-omission corrected for scheduled (-R) runs; --closed is deliberately
// marked uncorrected because that mode has no offered schedule to correct against.
type Result struct {
	Raw                                  string
	Requests                             int64
	NonOK                                int64
	Bytes                                int64
	Connect                              int64
	Read                                 int64
	Write                                int64
	Timeout                              int64
	Deadline                             int64
	DurationUS                           int64
	RPS                                  float64
	RateRatio                            float64
	ErrorRate                            float64
	HasErrorRate                         bool
	MaxScheduleLagUS                     float64
	WorkloadShare                        float64
	MinUS                                float64
	MaxUS                                float64
	MeanUS                               float64
	StdevUS                              float64
	P50, P75, P90, P95, P99, P999, P9999 float64
	LatencyHistogram                     string
	LatencyHistogramFormat               string
	LatencySamples                       int64
	Corrected                            bool
	CPUSeconds                           float64
}

func (r Result) SocketErrors() int64 { return r.Connect + r.Read + r.Write + r.Timeout + r.Deadline }
func (r Result) Errors() int64       { return r.NonOK + r.SocketErrors() }
