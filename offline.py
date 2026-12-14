"""Build fresh stores, measure both adapters and check deterministic proof fields."""

import argparse
import csv
from decimal import Decimal, ROUND_HALF_UP
import hashlib
import json
import os
from pathlib import Path
import shutil
from statistics import median
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parent
TRACES = {"P1": "all_approved", "P2": "alternate_reject", "P3": "reject_until_last"}
LENGTHS = (4, 8, 16, 32, 64, 128, 200)
METRICS = ("witness_bytes", "prove_ns", "verify_ns", "wire_verify_ns")


def load_panel(path):
    if path is None:
        return [{"ID": f"synthetic-{i}", "Value": i} for i in range(1, 94)]
    with path.open(encoding="utf-8-sig", newline="") as f:
        rows = sorted(csv.DictReader(f), key=lambda r: int(r["record_no"]))
    if [int(x["record_no"]) for x in rows] != list(range(1, 94)):
        raise ValueError("record_no must cover 1..93 exactly once")
    ids, cells, factors = set(), set(), []
    for r in rows:
        n = r["record_no"]
        year = int(r.get("year") or r["factor_year"])
        region = (r.get("region") or r["region_name_zh"]).strip()
        source = r["source_record_id"].strip()
        unit = (r.get("unit") or r["source_unit"]).strip().replace("₂", "2")
        if not source or not region or source in ids or (year, region) in cells:
            raise ValueError(f"invalid or duplicate identity at record {n}")
        if unit not in ("kgCO2/kWh", "tCO2/MWh"):
            raise ValueError(f"unsupported unit at record {n}")
        raw = Decimal(r["source_factor_value"])
        if not raw.is_finite() or raw < 0:
            raise ValueError(f"invalid factor at record {n}")
        value = int((raw * 10000).to_integral_value(rounding=ROUND_HALF_UP))
        if r.get("value_x1e4") and value != int(r["value_x1e4"]):
            raise ValueError(f"scaled value mismatch at record {n}")
        ids.add(source)
        cells.add((year, region))
        factors.append({"ID": source, "Value": value})
    regions = {region for _, region in cells}
    if len(regions) != 31 or cells != {
        (y, r) for y in (2021, 2022, 2023) for r in regions
    }:
        raise ValueError("expected same 31 regions in 2021, 2022 and 2023")
    return factors


def key(row):
    return tuple(
        str(row[k]) for k in ("L", "mix", "side", "sample", "cutoff", "query", "rep")
    )


def describe(values):
    return dict(min=min(values), median=median(values), max=max(values))


def run(args):
    panel = load_panel(args.panel)
    with (ROOT / "data/queries.csv").open(encoding="utf8") as f:
        refs = {key(row): row for row in csv.DictReader(f)}
    ledgers = json.loads((ROOT / "data/root_digests.json").read_text(encoding="utf8"))
    env = dict(os.environ, GOWORK="off", CGO_ENABLED="0")
    arch = subprocess.check_output(["go", "env", "GOARCH"], text=True, env=env).strip()
    native_arch = (
        "amd64"
        if os.name == "nt"
        and arch == "386"
        and os.getenv(
            "PROCESSOR_ARCHITEW6432", os.getenv("PROCESSOR_ARCHITECTURE", "")
        ).lower()
        == "amd64"
        else arch
    )
    out = args.output.resolve()
    if out.is_relative_to(ROOT):
        raise ValueError("choose a new output directory outside this repository")
    out.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory() as tmp:
        for target in sorted({arch, native_arch}):
            subprocess.run(
                [
                    "go",
                    "build",
                    "-mod=readonly",
                    "-trimpath",
                    "-o",
                    str(Path(tmp) / (target + ".exe")),
                    "./cmd/offline",
                ],
                cwd=ROOT / "index",
                check=True,
                env=dict(env, GOARCH=target),
            )
        env.update(GOMAXPROCS="1", GOGC="100")

        def invoke(folder, side, data):
            exe = Path(tmp) / (
                (native_arch if side in ("vc", "dmt") else arch) + ".exe"
            )
            return json.loads(
                subprocess.check_output(
                    [str(exe), str(folder), side, str(length), TRACES[mix]],
                    input=json.dumps(data).encode(),
                    env=env,
                )
            )

        summary = dict(
            mode="panel" if args.panel else "synthetic",
            rounds=args.rounds,
            native_arch=native_arch,
            proof_arch=arch,
            go=subprocess.check_output(["go", "version"], text=True).strip(),
            cells={},
        )
        samples = {}
        for rep in range(1, args.rounds + 1):
            for length in args.lengths:
                for mix in args.traces:
                    label = f"L{length:03d}-{mix}"
                    pairs, observations = samples.setdefault(label, ([], []))
                    with tempfile.TemporaryDirectory(dir=tmp) as workspace:
                        folder = Path(workspace)
                        raw = {}
                        order = (
                            ["vc", "dmt"]
                            if (
                                rep
                                + LENGTHS.index(length) * 3
                                + list(TRACES).index(mix)
                            )
                            % 2
                            else ["dmt", "vc"]
                        )
                        for side in order:
                            raw[side] = invoke(folder, side, panel)
                            roots = "".join(
                                s["root"] + "\n" for s in raw[side]["steps"]
                            )
                            digest = hashlib.sha256(roots.encode()).hexdigest()
                            if args.panel and digest != ledgers[label][side]:
                                raise ValueError(
                                    f"{label} {side}: root ledger differs. Check IDs, order and units."
                                )
                        if length in (32, 200) and [
                            q["output_sha256"] for q in raw["vc"]["queries"]
                        ] != [q["output_sha256"] for q in raw["dmt"]["queries"]]:
                            raise ValueError("native output mismatch")
                        pair = {"order": order}
                        for side, item in raw.items():
                            pair[side + "_bytes"] = item["final_space"]["bytes"]
                            pair[side + "_ms"] = (
                                sum(
                                    s["publish_ns"]
                                    for s in item["steps"]
                                    if not s["seed"]
                                )
                                / 1e6
                            )
                        pair["delta_ms"] = pair["vc_ms"] - pair["dmt_ms"]
                        pairs.append(pair)
                        proof_rows = []
                        if length in (32, 200):
                            sides = (
                                ["C0", "D0", "F0", "C1"]
                                if rep % 4 in (1, 2)
                                else ["F0", "C1", "C0", "D0"]
                            )
                            if rep % 2 == 0:
                                sides.reverse()
                            seen = {}
                            for side in sides:
                                adapter = "dmt" if side == "C1" else "vc"
                                shutil.copyfile(
                                    folder / (adapter + "-final.sqlite"),
                                    folder / "proof.sqlite",
                                )
                                queries = invoke(folder, side, raw[adapter]["queries"])
                                (folder / "proof.sqlite").unlink()
                                for i, q in enumerate(queries):
                                    q.update(
                                        L=length,
                                        mix=mix,
                                        side=side,
                                        rep=rep,
                                        sample="warmup" if i < 4 else "measured",
                                        cutoff=(
                                            "post"
                                            if q["position"]
                                            == len(raw[adapter]["steps"])
                                            else "pre"
                                        ),
                                        query="last" if q["version"] else "history",
                                    )
                                    identity = (q["sample"], q["cutoff"], q["query"])
                                    if (
                                        side != "C1"
                                        and seen.setdefault(
                                            identity, q["witness_sha256"]
                                        )
                                        != q["witness_sha256"]
                                    ):
                                        raise ValueError(
                                            "compact proof methods disagree"
                                        )
                                    if args.panel:
                                        ref = refs[key(q)]
                                        fields = [
                                            "root",
                                            "position",
                                            "version",
                                            "cid_hex",
                                            "witness_sha256",
                                            "witness_bytes",
                                            "output_sha256",
                                            "output_bytes",
                                        ]
                                        diff = [
                                            field
                                            for field in fields
                                            if str(q[field]) != ref[field]
                                        ]
                                        if diff:
                                            raise ValueError(
                                                f"{key(q)} differs in {diff}. Check panel IDs, order and units."
                                            )
                                    proof_rows.append(q)
                        observations.extend(proof_rows)
                        with (out / f"{label}-r{rep:02d}.json").open(
                            "w", encoding="utf8"
                        ) as f:
                            json.dump(dict(pair=pair, native=raw, proofs=proof_rows), f)
                        print(
                            label,
                            rep,
                            round(pair["delta_ms"], 2),
                            "ms",
                            len(proof_rows),
                            "compact queries",
                            flush=True,
                        )
                    stats = {
                        k: describe([p[k] for p in pairs])
                        for k in pairs[0]
                        if k != "order"
                    }
                    stats["saving_pct"] = 100 * (
                        1 - stats["vc_bytes"]["median"] / stats["dmt_bytes"]["median"]
                    )
                    stats["proofs"] = {}
                    for side in ("F0", "C1", "C0", "D0"):
                        for task in ("last", "history"):
                            subset = [
                                q
                                for q in observations
                                if q["sample"] == "measured"
                                and q["cutoff"] == "post"
                                and q["side"] == side
                                and q["query"] == task
                            ]
                            if subset:
                                stats["proofs"][side + "_" + task] = {
                                    k: describe([q[k] for q in subset]) for k in METRICS
                                }
                    summary["cells"][label] = stats
                    (out / "summary.json").write_text(
                        json.dumps(summary, indent=2), encoding="utf8"
                    )
    (out / "complete.json").write_text(
        json.dumps(
            {
                "cells": len(summary["cells"]),
                "pairs": len(summary["cells"]) * args.rounds,
            }
        )
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--panel", type=Path)
    parser.add_argument("--lengths", type=int, nargs="+", choices=LENGTHS, default=[32])
    parser.add_argument("--traces", nargs="+", choices=TRACES, default=["P3"])
    parser.add_argument("--rounds", type=int, choices=range(1, 11), default=1)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if len(set(args.lengths)) != len(args.lengths) or len(set(args.traces)) != len(
        args.traces
    ):
        parser.error("duplicate lengths or traces")
    run(args)
