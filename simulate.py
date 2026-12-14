"""Compile the three contracts and execute E1/E2 in fresh go-ethereum simulated backends."""

import argparse
import csv
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

from offline import ROOT, load_panel
from simulation.interval_model import model_rows
from simulation.enumerate_rules import parse_a04, p4_data


def compile_contracts():
    version = subprocess.check_output(["solc", "--version"], text=True)
    if "0.8.34+commit.80d5c536" not in version:
        raise RuntimeError("Use solc 0.8.34+commit.80d5c536")
    names = ["AuthorityGovernorV2", "FactorRegistryV2", "CarbonMatcherV2"]
    inp = dict(
        language="Solidity",
        sources={
            "contracts/solidity/"
            + n
            + ".sol": {
                "content": (ROOT / f"contracts/{n}.sol").read_text(encoding="utf8")
            }
            for n in names
        },
        settings=dict(
            evmVersion="shanghai",
            viaIR=True,
            optimizer=dict(enabled=True, runs=200),
            outputSelection={"*": {"*": ["abi", "evm.bytecode.object"]}},
        ),
    )
    result = json.loads(
        subprocess.check_output(
            ["solc", "--standard-json"], input=json.dumps(inp).encode()
        )
    )
    for msg in result.get("errors", []):
        if msg["severity"] == "error":
            raise RuntimeError(msg["formattedMessage"])
    artifacts = {}
    for n in names:
        item = result["contracts"]["contracts/solidity/" + n + ".sol"][n]
        artifacts[n] = dict(ABI=item["abi"], Bin=item["evm"]["bytecode"]["object"])
    expected = json.loads((ROOT / "simulation/creation_sha256.json").read_bytes())
    for name, contract in artifacts.items():
        if hashlib.sha256(bytes.fromhex(contract["Bin"])).hexdigest() != expected[name]:
            raise ValueError(
                "Creation bytecode differs from original deployment binding for " + name
            )
    return artifacts


def check_replacement(logs, plan):
    references = {}
    counts = {}
    for path, events in plan["paths"].items():
        for rep in range(1, plan["rounds_g0"] + 1):
            with (logs / f"g0-{path}-{rep:02d}.jsonl").open(encoding="utf8") as stream:
                records = list(map(json.loads, stream))
            states = [
                s for s in records if s["kind"] == "state" and s["event"] in events
            ]
            assert [s["event"] for s in states] == events
            overlaps = 0
            for state in states:
                iv = sorted(
                    (v["start"], v["end"] or 2**64)
                    for v in state["versions"]
                    if v["approved_at"] and (not v["end"] or v["start"] < v["end"])
                )
                overlaps += any(a[1] > b[0] for a, b in zip(iv, iv[1:]))
            queries = [x for x in records if x["kind"] == "query"]
            ambiguous = 0
            for q in queries:
                k = path, q["query_id"]
                actual = q["find_version"], q["find_value"]
                assert (
                    actual
                    == (q["enum_version"], q["enum_value"])
                    == references.setdefault(k, actual)
                )
                ambiguous += len(q["candidates"] or []) > 1
            stats = [
                overlaps,
                len(states),
                ambiguous,
                len(queries),
                sum(
                    (q["find_version"], q["find_value"])
                    != (q["enum_version"], q["enum_value"])
                    for q in queries
                ),
            ]
            assert counts.setdefault("G0-" + path, stats) == stats
    states, queries, _ = model_rows(plan)
    for path in plan["paths"]:
        s = [x for x in states if x["path"] == path]
        q = [x for x in queries if x["path"] == path]
        counts["G1-" + path] = [
            sum(bool(x["conflict_pairs"]) for x in s),
            len(s),
            sum(len(x["legal_candidates"]) > 1 for x in q),
            len(q),
            sum(
                (x["output_version"], x["output_value"])
                != references[path, x["query_id"]]
                for x in q
            ),
        ]
    with (ROOT / "data/replacement.csv").open(encoding="utf8") as f:
        for row in csv.DictReader(f):
            assert counts[row["group"] + "-" + row["path"]] == [
                int(row[k]) // int(row["rounds"])
                for k in (
                    "conflicts",
                    "states",
                    "ambiguous",
                    "paired_queries",
                    "errors",
                )
            ]
    return counts


def audit(trace, logs, plan):
    a04 = parse_a04(trace)[0]
    p4 = p4_data(logs, a04)[0]
    assert (len(a04), len(p4)) == (15627, 14)
    with (ROOT / "data/match.csv").open(encoding="utf8") as stream:
        baseline = {(x["trace"], x["id"]): x for x in csv.DictReader(stream)}
    totals = {}
    for row in a04 + p4:
        original = baseline.pop((row["trace"], row["id"]))
        assert row["truth_value"] == row["R0_value"]
        for rule in ("R0", "R1", "R2", "R3", "R3prime"):
            got = row[rule + "_v"]
            assert str(got) == original[rule + "_v"], (row["trace"], row["id"], rule)
            c = totals.setdefault(rule, dict(match=0, false_accept=0, wrong=0))
            c[
                (
                    "match"
                    if got == row["truth_v"]
                    else "false_accept" if not row["truth_v"] else "wrong"
                )
            ] += 1
    assert not baseline
    activity = next(r["t"] for r in p4 if r["id"] == "P4-02-before-pause")
    table7 = [
        [r["block"], r["R0_v"], r["R3_v"]]
        for r in p4
        if r["caller"] == "U"
        and r["t"] == activity
        and r["block"] in (26, 28, 29, 30, 31)
    ]
    assert len(table7) == 5
    return dict(
        table6=check_replacement(logs, plan),
        table7=table7,
        table8=totals,
        extra_visits=[sum(r["extra_visits"] for r in rows) for rows in (a04, p4)],
    )


def run(folder, panel):
    work = folder / "simulation"
    shutil.copytree(
        ROOT / "simulation",
        work,
        ignore=shutil.ignore_patterns("__pycache__", "generated"),
    )
    stage = folder / "stages/trajectories"
    stage.mkdir(parents=True)
    plan = json.loads((work / "protocol.json").read_bytes())
    for v in plan["versions"]:
        v["value_x1e4"] = panel[v["record_no"] - 1]["Value"]
    (work / "contracts/protocol.json").write_text(json.dumps(plan), encoding="utf8")
    env = dict(
        os.environ,
        GOWORK="off",
        CGO_ENABLED="0",
        A04_STAGE_ID="trajectories",
        A04_RUN_ID="paper",
        A04_OUT_DIR=str(stage),
        V12_E1_OUT=str(folder),
        BATCH1_E2_RAW_DIR=str(folder),
    )
    if os.name == "nt" and os.getenv("PROCESSOR_ARCHITECTURE") == "AMD64":
        env["GOARCH"] = "amd64"
    compiled = compile_contracts()
    subprocess.run(
        ["go", "run", "-mod=readonly", "./bindgen"],
        cwd=work,
        env=env,
        input=json.dumps(compiled).encode(),
        check=True,
    )
    hashes = {
        p.relative_to(work).as_posix(): hashlib.sha256(p.read_bytes()).hexdigest()
        for p in work.rglob("*")
        if p.is_file()
    }
    manifest = dict(
        run_id="paper",
        stage_id="trajectories",
        source_root=str(work),
        output_path="stages/trajectories",
        spec_sha256=hashes["protocol-notes.md"],
        source_sha256=hashes,
        expected_tests=["TestA04Trajectories"],
        scenario_seed=None,
        seed_reason="fixed scenarios; random ephemeral accounts",
    )
    (stage / "manifest.json").write_text(json.dumps(manifest), encoding="utf8")
    subprocess.run(
        [
            "go",
            "test",
            "-mod=readonly",
            "-count=1",
            "-timeout",
            "20m",
            "-run",
            "^(TestA04Trajectories|TestV12Batch1E1P4|TestBatch1E2AtomicG0)$",
            "./contracts",
        ],
        cwd=work,
        env=env,
        check=True,
        stdout=sys.stderr,
    )
    return audit(stage / "traces", folder, plan)


if __name__ == "__main__":
    if sys.version_info < (3, 12):
        sys.exit("simulate.py requires Python 3.12 or newer")
    if not __debug__:
        sys.exit("Run without -O to enable checks")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--panel", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        result = run(Path(tmp).resolve(), load_panel(args.panel))
    print(
        json.dumps(
            dict(mode="panel" if args.panel else "synthetic", **result), indent=2
        )
    )
