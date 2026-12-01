#!/usr/bin/env python3
"""Merge per-framework native benchmark runs into one report and print the summary tables."""
import json
import sys

sys.path.insert(0, "/home/z/my-project/breeze-benchmarker/scripts")
from native_bench import aggregate, overall_score  # noqa: E402


def main():
    inputs = sys.argv[1:-1]
    out = sys.argv[-1]
    results = {}
    for path in inputs:
        with open(path) as f:
            d = json.load(f)
        results.update(d["results"])
    agg = aggregate(results)
    score = overall_score(agg)
    merged = {"meta": {"driver": "native-bench-v1"}, "results": results,
              "aggregate": agg, "overall_score": score}
    with open(out, "w") as f:
        json.dump(merged, f, indent=2)

    # ---- console summary
    print(f"{'framework':<18} {'endpoint':<20}  {'capacity rps':>12}  {'ramp avg rps':>12}  "
          f"{'p50 µs':>8} {'p99 µs':>8}  {'err%':>6}  valid")
    for fw in agg:
        for key, ep in sorted(agg[fw].items()):
            cap, ramp = ep.get("capacity"), ep.get("ramp")
            if not cap or not cap["valid"]:
                continue
            line = (f"{fw:<18} {key:<20}  {cap['throughput_median']:>12.0f}  "
                    f"{ramp['throughput_median']:>12.0f}  "
                    f"{ramp['lat_p50_us']:>8.0f} {ramp['lat_p99_us']:>8.0f}  "
                    f"{ramp['error_rate_max']*100:>5.2f}%  {'OK' if ramp['valid'] else ramp.get('invalid_reason','')}")
            print(line)
    print("\noverall score (geometric mean of capacity vs suite best, %):")
    for fw, s in sorted(score.items(), key=lambda kv: -kv[1]):
        print(f"  {fw:<18} {s}")


if __name__ == "__main__":
    main()
