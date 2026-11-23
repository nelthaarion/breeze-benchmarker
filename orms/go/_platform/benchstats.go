package main

// Injected by the platform as zz_benchstats.go. Serves cumulative runtime allocation counters on a
// SEPARATE port (:9100) so allocs/op and B/op can be measured without adding a route to the
// implementation under test. Implementations may not contain files with this name.

import (
	"encoding/json"
	"net/http"
	"runtime"
)

func init() {
	go func() {
		mux := http.NewServeMux()
		mux.HandleFunc("/stats", func(w http.ResponseWriter, r *http.Request) {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]uint64{"allocs_total": m.Mallocs, "alloc_bytes_total": m.TotalAlloc})
		})
		_ = http.ListenAndServe(":9100", mux)
	}()
}
