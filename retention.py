"""Reissue historical proofs, verify fields and check mutations (paper Table 10)."""

import argparse
from collections import Counter
import csv
import gzip
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile

from offline import ROOT, LENGTHS, TRACES, load_panel

SEED = "batch1-20261114-E5-v1"
SCOPES = ("near31", "far", "target")
CIDS = ("ff" * 31 + "00", "40" * 32, "ff" * 32)


def pick(l, m, p, s, n, label):
    key = "|".join(map(str, (SEED, l, m, p, s, label)))
    return int.from_bytes(hashlib.sha256(key.encode()).digest()[:8], "big") % n


def events(length, mix):
    states = [[], [], []]
    for i, count in enumerate((2, 2, length)):
        for v in range(1, count + 1):
            reject = 1 < v < count and (mix == "P3" or (mix == "P2" and v % 2 == 1))
            states[i].append("submit")
            yield states
            for event in ["reject"] if reject else ["verify", "approve"]:
                states[i][-1] = event
                yield states


def prepare(base, panel, cells):
    source = base / "source-map.csv"
    coordinates = base / "frozen-mutation-coordinates.csv"
    with source.open("w", encoding="utf8", newline="") as f:
        w = csv.writer(f)
        w.writerow(
            [
                "series",
                "cid_hex",
                "version",
                "record_no",
                "source_record_id",
                "value_x1e4",
            ]
        )
        g = 0
        for s, limit in enumerate((2, 2, 200)):
            for v in range(1, limit + 1):
                r = panel[g % 93]
                w.writerow([SCOPES[s], CIDS[s], v, g % 93 + 1, r["ID"], r["Value"]])
                g += 1
    with coordinates.open("w", encoding="utf8", newline="") as f:
        w = csv.writer(f)
        w.writerow(
            [
                "L",
                "mix",
                "position",
                "series",
                "n",
                "single_version",
                "swap_adjacent_first",
                "delete_rejected_version",
                "foreign_position",
            ]
        )
        for l, m in cells:
            for p, rr in enumerate(events(l, m), 1):
                for s, rows in enumerate(rr):
                    if not rows:
                        continue
                    n = len(rows)
                    rejected = [i + 1 for i, k in enumerate(rows) if k == "reject"]
                    w.writerow(
                        [
                            l,
                            m,
                            p,
                            SCOPES[s],
                            n,
                            1 + pick(l, m, p, SCOPES[s], n, "single"),
                            1 + pick(l, m, p, SCOPES[s], n - 1, "swap") if n > 1 else 0,
                            (
                                rejected[
                                    pick(l, m, p, SCOPES[s], len(rejected), "delete")
                                ]
                                if rejected
                                else 0
                            ),
                            p - 1,
                        ]
                    )
    (base / "freeze.json").write_text(
        json.dumps(
            dict(
                map_sha256=hashlib.sha256(source.read_bytes()).hexdigest(),
                mutation_manifest_sha256=hashlib.sha256(
                    coordinates.read_bytes()
                ).hexdigest(),
            )
        )
    )


def count(folder, side):
    status = json.loads((folder / (side + "-status.json")).read_bytes())
    if status["result"] != "pass":
        raise RuntimeError("proof verification failed")
    c = Counter(earlier=0, final=0, valid=0, mutations=0, rejected=0)
    with gzip.open(folder / (side + "-requests.csv.gz"), "rt", encoding="utf8") as f:
        for r in csv.DictReader(f):
            if r["generated"] == "1":
                c[
                    "final" if int(r["position"]) == status["positions"] else "earlier"
                ] += 1
                c["valid"] += int(r["native_accepted"])
    with gzip.open(folder / (side + "-mutations.csv.gz"), "rt", encoding="utf8") as f:
        for r in csv.DictReader(f):
            if r["applicable"] == "1":
                c["mutations"] += 1
                c["rejected"] += int(r["native_accepted"] == "0")
    return c


def run(args):
    panel = load_panel(args.panel)
    with (ROOT / "data/retention.csv").open(encoding="utf8") as f:
        expected = {(r["cell"], r["side"]): r for r in csv.DictReader(f)}
    cells = [(l, m) for l in args.lengths for m in args.traces]
    if len(set(cells)) != len(cells):
        raise ValueError("duplicate cell")
    totals = {k: Counter() for k in ("I0", "I1", "I3")}
    env = dict(os.environ, GOWORK="off", CGO_ENABLED="0")
    if os.name == "nt" and os.getenv("PROCESSOR_ARCHITECTURE") == "AMD64":
        env["GOARCH"] = "amd64"
    with tempfile.TemporaryDirectory() as tmp:
        base = Path(tmp).resolve()
        exe = base / "check.exe"
        subprocess.run(
            ["go", "build", "-mod=readonly", "-o", str(exe), "./cmd/retention"],
            cwd=ROOT / "index",
            env=env,
            check=True,
        )
        prepare(base, panel, cells)
        for l, m in cells:
            subprocess.run(
                [str(exe), "-out", str(base), "-L", str(l), "-mix", m],
                check=True,
                env=dict(env, GOMAXPROCS="2"),
            )
            label = f"L{l:03d}-{m}"
            for side in totals:
                c = count(base / label, side)
                ref = expected[label, side]
                for field in ("earlier", "final", "valid", "mutations", "rejected"):
                    if c[field] != int(ref[field]):
                        raise ValueError((label, side, field, c[field], ref[field]))
                totals[side].update(c)
    print(
        json.dumps(
            dict(
                mode="panel" if args.panel else "synthetic",
                cells=len(cells),
                totals=totals,
            ),
            indent=2,
        )
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--panel", type=Path)
    parser.add_argument("--lengths", type=int, nargs="+", choices=LENGTHS, default=[4])
    parser.add_argument("--traces", nargs="+", choices=TRACES, default=["P3"])
    run(parser.parse_args())
