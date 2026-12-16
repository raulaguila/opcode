"""Compare paired observations from the same planner, model, case and run."""
import json
import math
import statistics
import sys


def compare(rows):
    pairs = {}
    for row in rows:
        key = (row["client"], row["planner"], row["case"], row["run"])
        pair = pairs.setdefault(key, {})
        mode = row["mode"]
        if mode not in ("direct", "delegated") or mode in pair or type(row["passed"]) is not bool:
            raise ValueError("expected a unique direct/delegated observation with an independent verdict")
        pair[mode] = row
    if not pairs or any(len(pair) != 2 for pair in pairs.values()):
        raise ValueError("supply matched runs")
    results = []
    for client, planner in sorted({k[:2] for k in pairs}):
        selected = [pair for key, pair in pairs.items() if key[:2] == (client, planner)]
        out = dict(client=client, planner=planner, pairs=len(selected))
        for mode in ("direct", "delegated"):
            out[mode+"_passed"] = sum(p[mode]["passed"] for p in selected)
        valid = [p for p in selected if all(r["passed"] for r in p.values())]
        out["both_passed"] = len(valid)
        for metric in ("seconds", "planner_tokens", "cost_usd"):
            values = []
            for pair in valid:
                a, b = pair["direct"].get(metric), pair["delegated"].get(metric)
                if not all(type(x) in (float, int) and math.isfinite(x) and x >= 0 for x in (a,b)):
                    break
                values.append(a-b)
            out["median_direct_minus_delegated_"+metric] = statistics.median(values) if values and len(values)==len(valid) else None
        results.append(out)
    return results


if __name__ == "__main__":
    print(json.dumps(compare(json.loads(line) for line in sys.stdin), indent=2))
