"""Summarize measured CSV rows. No values are imputed for missing experiments."""
import csv
import html
import math
import statistics
import sys
from collections import defaultdict
from pathlib import Path

raw = Path(sys.argv[1])
with raw.open(encoding="utf-8", newline="") as f:
    rows = list(csv.DictReader(f))
if not rows:
    raise SystemExit("No measured operations in CSV")
groups = defaultdict(list)
for row in rows:
    groups[(row["tool"], row["workload"], int(row["concurrency"]),
            int(row["size_bytes"]), row["cache_state"])].append(row)

def percentile(values, p):
    return values[max(0, math.ceil(p * len(values)) - 1)] if values else ""

summary = []
for key, sample in sorted(groups.items()):
    passed = [r for r in sample if r["success"] == "true"]
    times = sorted(float(r["latency_ms"]) for r in passed)
    per_run = defaultdict(list)
    for r in sample:
        per_run[r["run"]].append(r)
    rates = []
    speeds = []
    for batch in per_run.values():
        seconds = float(batch[0]["batch_seconds"])
        if seconds > 0:
            good = sum(r["success"] == "true" for r in batch)
            rates.append(good / seconds)
            speeds.append(good * key[3] / 1048576 / seconds)
    summary.append(dict(zip(("tool","workload","workers","size","cache"),key),
        samples=len(sample), success=len(passed)/len(sample),
        p50=percentile(times,.5), p95=percentile(times,.95),
        p99=percentile(times,.99), ops_s=statistics.median(rates) if passed and rates else "",
        mib_s=statistics.median(speeds) if passed and speeds else "",
        batch_median_s=statistics.median(float(batch[0]["batch_seconds"]) for batch in per_run.values()),
        cache_max_bytes=max((int(r["cache_bytes"]) for r in sample if r["cache_bytes"]), default="")))

def save(name, data):
    if data:
        with raw.with_name(name).open("w",encoding="utf-8",newline="") as f:
            w=csv.DictWriter(f,fieldnames=list(data[0]))
            w.writeheader()
            w.writerows(data)

save("summary.csv", summary)

def svg(name, title, unit, points):
    if not points:
        return
    width, base = 960, 300
    height=75+len(points)*24
    maximum=max((v for _,v in points),default=1) or 1
    parts=[f'<svg xmlns="http://www.w3.org/2000/svg" width="{width}" height="{height}" viewBox="0 0 {width} {height}">',
           f'<rect width="{width}" height="{height}" fill="#f5f8fc"/>',
           f'<text x="24" y="30" fill="#14304d" font-size="21" font-weight="bold">{html.escape(title)}</text>',
           f'<text x="{base}" y="50" fill="#425a70" font-size="12">{html.escape(unit)}</text>']
    for i,(label,value) in enumerate(points):
        y=62+24*i
        bar=value/maximum*545
        color="#147d91" if label.startswith("api") else "#4e70b4" if label.startswith("goofys") else "#a56433"
        parts.extend([f'<text x="24" y="{y+13}" fill="#14304d" font-size="12">{html.escape(label)}</text>',
                      f'<rect x="{base}" y="{y}" width="{bar:.2f}" height="16" fill="{color}"/>',
                      f'<text x="{base+bar+7:.2f}" y="{y+13}" fill="#14304d" font-size="12">{value:.4g}</text>'])
    raw.with_name(name).write_text("\n".join(parts+["</svg>"]),encoding="utf-8")

def label(r):
    return f'{r["tool"]} · {r["workload"]} · {r["cache"]} · workers={r["workers"]}'

large=max(r["size"] for r in summary if r["workload"]=="B1")
svg("b1-b2-throughput.svg","B1/B2. Sequential I/O","MiB/s, median run",[
    (label(r),r["mib_s"]) for r in summary if r["workload"] in ("B1","B2")
    and r["size"]==large and r["mib_s"]!=""])
svg("b3-b4-latency.svg","B3/B4. Small objects","Milliseconds, successful operations",[
    (label(r)+" · "+p,r[p]) for r in summary if r["workload"] in ("B3","B4")
    for p in ("p50","p95","p99") if r[p]!=""])
for field,unit in [("p95","Milliseconds, p95"),("ops_s","Operations/s, median run")]:
    svg(f"b5-{field}.svg","B5. Random read",unit,[(label(r),r[field]) for r in summary
                                               if r["workload"]=="B5" and r[field]!=""])
matrix=[]
for (tool,work,_,_,_),sample in groups.items():
    if work not in ("B6","B7"):
        continue
    count=sum(r["success"]=="true" for r in sample)
    if count==len(sample):
        outcome="emulated by object rewrite" if work=="B6" else "supported"
    elif all(r["error"]=="unsupported" for r in sample):
        outcome="unsupported"
    else:
        outcome=f"failed or partial ({count}/{len(sample)})"
    row=dict(tool=tool,workload=work,workers=sample[0]["concurrency"],observed=outcome)
    matrix.append(row)
save("compatibility.csv",matrix)
