"""Offline E1 analysis. The only contracts observed are unchanged local simulated V2 contracts."""

import hashlib
import itertools
import json
from collections import Counter, defaultdict

RULES = ("R0", "R1", "R2", "R3", "R3prime", "A1", "A2", "R1s")
ZERO = (0, 0)
SCENARIOS = (
    "disabled",
    "no_approved",
    "before_first",
    "gap_or_after_end",
    "paused",
    "security_archive",
    "below_floor",
    "private_denied",
    "normal_archive_allowed",
    "approved_public",
    "approved_private",
)
TAGS = (
    "future_activity",
    "at_left_endpoint",
    "at_right_endpoint",
    "after_approval_before_start",
    "unapproved_interval_also_covers",
    "relaxed_floor_alone",
    "relaxed_visibility_alone",
)
SURFACES = ("FindMatch", "CurrentEffectiveVersion", "EstimateEmission")
ERR = {
    "MATCH:future activity": "future_activity",
    "MATCH:no live factor covers (t,s)": "no_match",
    "MATCH:not enterprise": "not_enterprise",
    "MATCH:duplicate calculation": "duplicate",
    "MATCH:zero calculation": "zero_id",
    "MATCH:no enterprise org": "no_org",
}


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def pack(obj):
    return json.dumps(obj, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def sha(obj):
    return hashlib.sha256(pack(obj).encode()).hexdigest()


def lines(path):
    with path.open(encoding="utf-8-sig") as f:
        for line_no, line in enumerate(f, 1):
            yield line_no, json.loads(line)


def dump(path, obj):
    path.write_text(
        json.dumps(obj, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )


def snapshot(raw, cid, actors, approved, slots):
    vs = []
    for n in range(1, int(raw[cid + ".latestVer"]) + 1):
        key = f"{cid}.F.{n}."
        vs.append(
            dict(
                n=n,
                s=int(raw[key + "validFrom"]),
                e=int(raw[key + "validTo"]),
                state=int(raw[key + "state"]),
                secure=raw[key + "securityArchived"] == "true",
                approved_at=int(raw[key + "approvedAt"]),
                event_time=approved.get(f"{cid}/{n}", 0),
                value=int(raw[key + "value"]),
                owner=raw[key + "ownerOrgIdHash"],
                prev=int(raw[key + "prevVer"]),
            )
        )
    return dict(
        disabled=raw[cid + ".cidSecurityStatus"] == "1",
        floor=int(raw[cid + ".recoveryFloorVersion"]),
        vs=vs,
        slot=slots.get(cid, 0),
        callers={
            a: [int(raw[a + ".role"]), raw[a + ".org"], raw[a + ".address"]]
            for a in actors
        },
    )


def interval_audit(s):
    vs = s["vs"]
    for v in vs:
        assert (
            v["event_time"] == v["approved_at"]
        )  # receipt vs independent storage read
        assert v["prev"] == v["n"] - 1
        assert v["e"] == 0 or v["s"] <= v["e"]
        assert bool(v["event_time"]) == (v["state"] in (4, 6, 7))
    approved = [v for v in vs if v["event_time"] and (not v["e"] or v["s"] < v["e"])]
    pairs = list(itertools.combinations(approved, 2))
    for a, b in pairs:
        assert (a["e"] and a["e"] <= b["s"]) or (b["e"] and b["e"] <= a["s"]), (a, b)
    return len(approved), len(pairs)


def decide(s, who, t, T):
    vs, role, org = s["vs"], *s["callers"][who][:2]
    approved = [v for v in vs if v["event_time"]]
    # Enumerate event-confirmed approvals forwards, independent of both the storage linked list and expected tuples.
    covering = [v for v in approved if v["s"] <= t and (v["e"] == 0 or t < v["e"])]
    eligible = [
        v
        for v in covering
        if not s["disabled"]
        and v["n"] >= s["floor"]
        and (v["state"] == 4 or (v["state"] == 6 and not v["secure"]))
        and (v["owner"] == "0" or v["owner"] == org or role in (1, 3))
    ]
    assert len(covering) <= 1 and len(eligible) <= 1
    truth = (eligible[0]["n"], eligible[0]["value"]) if eligible else ZERO

    def state_ok(v):
        return v["state"] in (4, 6) and not v["secure"]

    def visible(v):
        return v["owner"] in ("0", org) or role in (1, 3)

    def gate(v):
        return state_ok(v) and v["n"] >= s["floor"] and visible(v)

    def usable(v):
        return (v["n"], v["value"]) if v else ZERO

    def walk(rule):
        n, path = len(vs), []
        while n and not s["disabled"]:
            v = vs[n - 1]
            path.append(n)
            if t >= v["s"] and (not v["e"] or t < v["e"]):
                if v["state"] in (4, 6, 7):
                    ok = (
                        state_ok(v)
                        and (n >= s["floor"] or rule == "A1")
                        and (visible(v) or rule == "A2")
                    )
                    if ok or rule != "R3prime":
                        return usable(v) if ok else ZERO, path
            n = v["prev"]
        return ZERO, path

    res = {}
    res["R0"], basepath = walk("R0")
    res["R3prime"], longpath = walk("R3prime")
    res["A1"], _ = walk("A1")
    res["A2"], _ = walk("A2")
    v = next(iter(covering), None)
    r1 = next((x for x in reversed(vs) if x["approved_at"] and gate(x)), None)
    r2 = max(
        (x for x in vs if 0 < x["approved_at"] <= t),
        key=lambda x: (x["approved_at"], x["n"]),
        default=None,
    )
    r3 = (
        v
        if v and gate(v)
        else next(
            (
                x
                for x in reversed(vs)
                if v
                and x["n"] < v["n"]
                and x["approved_at"]
                and x["s"] <= t
                and gate(x)
            ),
            None,
        )
    )
    slot = vs[s["slot"] - 1] if s["slot"] else None
    for name, candidate in (
        ("R1", r1),
        ("R2", r2 if r2 and gate(r2) else None),
        ("R3", r3),
        ("R1s", slot if slot and gate(slot) else None),
    ):
        res[name] = ZERO if s["disabled"] else usable(candidate)
    assert res["R0"] == truth == res["R3prime"], (who, t, truth, res)
    assert basepath == longpath[: len(basepath)]
    if s["disabled"]:
        scene = "disabled"
    elif not approved:
        scene = "no_approved"
    elif not v:
        scene = (
            "before_first" if t < min(x["s"] for x in approved) else "gap_or_after_end"
        )
    elif v["state"] == 7:
        scene = "paused"
    elif v["secure"]:
        scene = "security_archive"
    elif v["n"] < s["floor"]:
        scene = "below_floor"
    elif not visible(v):
        scene = "private_denied"
    elif v["state"] == 6:
        scene = "normal_archive_allowed"
    else:
        scene = "approved_public" if v["owner"] == "0" else "approved_private"
    tags = [
        name
        for name, yes in zip(
            TAGS,
            [
                t > T,
                any(t == x["s"] for x in approved),
                any(x["e"] and t == x["e"] for x in approved),
                any(x["approved_at"] <= t < x["s"] for x in approved),
                any(
                    not x["event_time"] and x["s"] <= t and (not x["e"] or t < x["e"])
                    for x in vs
                ),
                truth == ZERO and res["A1"] != ZERO,
                truth == ZERO and res["A2"] != ZERO,
            ],
        )
        if yes
    ]
    return truth, res, scene, tags, basepath, longpath


def error_class(error):
    return ERR[error.removeprefix("execution reverted: ")] if error else "allowed"


def parse_a04(trace, sink=None):
    rows, calls, formal, inv, states, source, branches = [], [], [], [], [], {}, []
    refs = sorted(trace.rglob("queries.jsonl"))
    assert len(refs) == 12
    for queryfile in refs:
        leaf = queryfile.parent
        seals = json.loads((leaf / "SHA256SUMS").read_text(encoding="utf-8-sig"))
        for name in ("steps.jsonl", "queries.jsonl", "initial.json"):
            file = leaf / name
            assert digest(file) == seals[name], file
            source[str(file.resolve())] = seals[name]
        stepmap, approvals, slots, branch_count = {}, {}, {}, Counter()
        for line, e in lines(leaf / "steps.jsonl"):
            if e["kind"] != "step_completed":
                continue
            st, before, after = e["step"], e["before"], e["after"]
            result, history = e["result"], e["history"]
            assert e["complete"] and not e["violations"] and not e["failure_type"]
            assert (
                before["complete"]
                and not before["errors"]
                and after["complete"]
                and not after["errors"]
            )
            assert after["block_hash"] == after["end_block_hash"] == e["header"]["hash"]
            tag = e["case_id"] + "/" + e["branch_id"]
            id_ = st["id"]
            aftactors, befactors = (
                after["manifest"]["actors"],
                before["manifest"]["actors"],
            )
            if st["query"]["surface"] == "commit":
                q, op = st["query"], e["public_operation"]
                assert op and result["mined"] and result["tx"] == op["transaction_hash"]
                rc = json.loads(op["receipt_json"])
                assert (
                    int(rc["status"], 16) == result["receipt"]
                    and int(rc["transactionIndex"], 16) == 0
                )
                assert (
                    rc["blockHash"] == after["block_hash"]
                    and rc["transactionHash"] == result["tx"]
                )
                pre = snapshot(before["raw"], q["cid"], befactors, approvals, slots)
                t, T = int(q["activity_ts"]), int(result["time"])
                who, rec = q["caller"], st["record"]
                role, org = pre["callers"][who][:2]
                value, _, _, _, _, _ = decide(pre, who, t, T)
                processed = before["raw"][rec + ".processed"] == "true"
                stage = (
                    "not_enterprise"
                    if role != 4
                    else (
                        "zero_id"
                        if int(q["calculation_id"], 16) == 0
                        else (
                            "future_activity"
                            if t > T
                            else (
                                "no_org"
                                if org == "0"
                                else (
                                    "duplicate"
                                    if processed
                                    else "no_match" if not value[0] else "allowed"
                                )
                            )
                        )
                    )
                )
                actual_class = error_class(op["revert_error"])
                assert (stage == actual_class) and (
                    (stage == "allowed") == bool(result["receipt"])
                )
                em = None
                factor_version = None
                real_value = None
                if stage == "allowed":
                    (ev,) = [
                        x["fields"]
                        for x in result["events"]
                        if x["kind"] == "EmissionCalculatedV2"
                    ]
                    em, factor_version = int(ev["emissionX1e4"]), int(
                        ev["factorVersion"]
                    )
                    real_value = em // int(q["activity_data"])
                    assert value == (factor_version, real_value) and em == value[
                        1
                    ] * int(q["activity_data"])
                    assert (
                        ev["cid"] == before["raw"][q["cid"] + ".cidHash"]
                        and ev["orgIdHash"] == org
                    )
                    assert (
                        ev["calculationId"] == q["calculation_id"]
                        and int(ev["calculatedAt"]) == T
                    )
                    assert (
                        int(after["raw"][rec + ".emissionX1e4"]) == em
                        and int(after["raw"][rec + ".factorVersion"]) == factor_version
                    )
                    assert (
                        after["raw"][rec + ".processed"]
                        == after["raw"][rec + ".exists"]
                        == "true"
                    )
                else:
                    assert not [
                        x
                        for x in (result["events"] or [])
                        if x["kind"] == "EmissionCalculatedV2"
                    ]
                    assert {
                        k: v
                        for k, v in before["raw"].items()
                        if k.startswith(rec + ".")
                    } == {
                        k: v for k, v in after["raw"].items() if k.startswith(rec + ".")
                    }
                formal.append(
                    dict(
                        trace=tag,
                        step=id_,
                        record=rec,
                        caller=who,
                        role=role,
                        org=org,
                        t=t,
                        T=T,
                        before_block=before["block_number"],
                        before_hash=before["block_hash"],
                        receipt_block=after["block_number"],
                        receipt_hash=after["block_hash"],
                        tx=result["tx"],
                        tx_index=0,
                        receipt_status=result["receipt"],
                        amount=q["activity_data"],
                        calculation_id=q["calculation_id"],
                        processed_before=processed,
                        entry=stage,
                        oracle_v=value[0],
                        oracle_value=value[1],
                        actual_v=factor_version,
                        implied_value=real_value,
                        emission_x1e4=em,
                        actual_error=op["revert_error"],
                        source_line=line,
                    )
                )
            for ev in result["events"] or []:
                if ev["kind"] != "Approved":
                    continue
                k = ev["key"]
                assert (
                    k not in approvals
                    and result["receipt"] == 1
                    and ev["contract"].lower() == after["contracts"][1].lower()
                )
                approvals[k] = int(after["time"])
                cid, n = k.split("/")
                slots[cid] = int(
                    n
                )  # prescribed one-slot update only on successful approval
            facts = {
                f["key"]: int(f["time"])
                for f in (history["facts"] or [])
                if f["kind"] == "Approved"
                and f["mined"]
                and f["status"] == 1
                and f["complete"]
            }
            assert (
                history["complete"]
                and facts == approvals
                and set(approvals) == set(history["observed_approved"] or [])
            )
            projection = {}
            for cid in after["scope"]:
                ss = snapshot(after["raw"], cid, aftactors, approvals, slots)
                a, pairs = interval_audit(ss)
                projection[cid] = ss
                state_id = tag + "/" + id_ + "/" + cid
                inv.append(
                    dict(
                        state_id=state_id,
                        block_hash=after["block_hash"],
                        approved_nonempty=a,
                        interval_pairs=pairs,
                        overlaps=0,
                    )
                )
                states.append(
                    dict(
                        state_id=state_id,
                        block=after["block_number"],
                        block_hash=after["block_hash"],
                        T=after["time"],
                        cid=cid,
                        physical_cid=after["raw"][cid + ".cidHash"],
                        source_line=line,
                        **ss,
                    )
                )
            stepmap[id_] = (
                after["block_hash"],
                int(after["block_number"]),
                int(after["time"]),
                projection,
                after["raw"],
            )
        for group in itertools.batched(lines(queryfile), 3):
            assert len(group) == 3
            (line, find), (_, current), (_, estimate) = group
            assert tuple(x["query_id"].rsplit("/", 1)[-1] for _, x in group) == SURFACES
            q = find["query"]
            cid = q["cid"]
            who = q["caller"]
            t = int(q["activity_ts"])
            amount = int(q["activity_data"])
            sid = find["step_id"]
            h, block, T, proj, raw = stepmap[sid]
            common = {k: v for k, v in q.items() if k != "surface"}
            for _, x in group:
                assert {k: v for k, v in x["query"].items() if k != "surface"} == common
                assert (
                    x["complete"]
                    and x["step_id"] == sid
                    and x["actual"]["block_hash"] == h == x["expected"]["block_hash"]
                )
            out = record(
                tag,
                sid,
                find["query_id"],
                cid,
                raw[cid + ".cidHash"],
                who,
                t,
                T,
                block,
                h,
                amount,
                proj[cid],
                line,
            )
            truth = (out["truth_v"], out["truth_value"])
            want = find["expected"]["expected_tuple"]
            assert truth == (want["version"], int(want["value"]))
            for (cl, e), method in zip(group, SURFACES):
                ar = e["actual"]
                actual = (
                    ar["version"],
                    int(ar["value"]) if ar["value"] is not None else None,
                )
                er = error_class(ar["error"])
                entry = (
                    "future_activity"
                    if method == SURFACES[2] and t > T
                    else (
                        "no_match"
                        if method == SURFACES[2] and not truth[0]
                        else "allowed"
                    )
                )
                em = int(e["emission_x1e4"]) if e["emission_x1e4"] is not None else None
                assert er == entry == e["expected"]["entry"]
                if entry == "allowed":
                    assert actual == truth
                    if method == SURFACES[2]:
                        assert em == amount * truth[1]
                else:
                    assert actual == (0, None) and em is None
                calls.append(
                    dict(
                        trace=tag,
                        step=sid,
                        query_id=e["query_id"],
                        method=method,
                        cid=cid,
                        caller=who,
                        t=t,
                        T=T,
                        block=block,
                        block_hash=h,
                        amount=amount,
                        oracle_v=truth[0],
                        oracle_value=truth[1],
                        expected_entry=entry,
                        actual_v=actual[0],
                        actual_value=actual[1],
                        emission_x1e4=em,
                        raw_error=ar["error"],
                        source_line=cl,
                    )
                )
                branch_count[(method, entry)] += 1
            rows.append(out)
        branches.append(
            dict(
                trace=tag,
                steps=len(stepmap),
                methods={
                    m: {k[1]: n for k, n in branch_count.items() if k[0] == m}
                    for m in SURFACES
                },
            )
        )
    assert (
        len(rows) == 15627
        and len(calls) == 46881
        and len(formal) == 33
        and sum(x["steps"] for x in branches) == 230
    )
    if sink is not None:
        dump(sink / "a04-primary-branches.json", branches)
    return rows, calls, formal, inv, states, source, branches


def record(
    trace,
    step,
    qid,
    cid,
    physical_cid,
    who,
    t,
    T,
    block,
    block_hash,
    amount,
    s,
    source_line,
):
    truth, res, scene, tags, basepath, longpath = decide(s, who, t, T)
    role, org, address = s["callers"][who]
    # Physical: exact registry read. Semantic: matching-relevant snapshot, caller, relative time and inputs;
    # all nonzero factor dates are translated relative to t (0 remains marked as absent).
    normalized = [
        [v[k] for k in ("n", "value", "state", "secure", "prev", "owner")]
        + [v[k] - t if v[k] else None for k in ("s", "e", "approved_at")]
        for v in s["vs"]
    ]
    return dict(
        trace=trace,
        step=step,
        id=qid,
        cid=cid,
        caller=who,
        org=org,
        role=role,
        t=t,
        T=T,
        block=block,
        block_hash=block_hash,
        amount=amount,
        truth_v=truth[0],
        truth_value=truth[1],
        scene=scene,
        tags="|".join(tags),
        slot=s["slot"],
        **{
            k + "_" + part: res[k][i]
            for k in RULES
            for i, part in enumerate(("v", "value"))
        },
        R0_visits=len(basepath),
        R3prime_visits=len(longpath),
        extra_visits=len(longpath) - len(basepath),
        R0_path="|".join(map(str, basepath)),
        R3prime_path="|".join(map(str, longpath)),
        physical_key=sha(
            [block_hash, physical_cid, address.lower().removeprefix("0x"), t]
        ),
        semantic_key=sha(
            [physical_cid, who, role, org, T - t, s["disabled"], s["floor"], normalized]
        ),
        source_line=source_line,
    )


def p4_data(root, base):
    observed, endorsed, by_block, usedp, useds, seen_states = {}, {}, [], {}, {}, {}
    for _, event in lines(root / "p4-events.jsonl"):
        rc = event["receipt"]
        assert (
            int(rc["status"], 16) == 1
            and rc["transactionHash"] == event["tx"]
            and rc["blockHash"] == event["block_hash"]
        )
        assert (
            int(rc["blockNumber"], 16) == event["block"]
            and int(rc["transactionIndex"], 16) == event["tx_index"] == 0
        )
        if event["approved_version"]:
            n = event["approved_version"]
            assert event["kind"] == "vote" and n not in observed
            observed[n] = event["time"]
            by_block.append((event["block"], n))
    for r in base:
        prev = r["trace"] + "/" + r["id"]
        usedp.setdefault(r["physical_key"], prev)
        useds.setdefault(r["semantic_key"], prev)
    rows, calls, de, inv, states = [], [], [], [], []
    for line, q in lines(root / "p4-observations.jsonl"):
        for v in q["versions"]:
            assert v["event_time"] == (observed[v["n"]] if v["approved_at"] else 0)
        slot = [n for b, n in by_block if b <= q["block"]][-1]
        s = dict(
            disabled=q["disabled"],
            floor=q["floor"],
            slot=slot,
            vs=q["versions"],
            callers={q["caller"]: [q["role"], q["org"], q["address"]]},
        )
        assert q["latest"] == len(s["vs"])
        a, p = interval_audit(s)
        sid = "P4/b" + str(q["block"]) + "/" + q["cid"]
        if sid not in seen_states:
            inv.append(
                dict(
                    state_id=sid,
                    block_hash=q["hash"],
                    approved_nonempty=a,
                    interval_pairs=p,
                    overlaps=0,
                )
            )
            seen_states[sid] = dict(
                state_id=sid,
                block=q["block"],
                block_hash=q["hash"],
                T=q["T"],
                cid=q["cid"],
                physical_cid=q["physical_cid"],
                source_line=line,
                **s,
            )
        else:
            seen_states[sid]["callers"].update(s["callers"])
        r = record(
            "P4",
            "b" + str(q["block"]),
            q["id"],
            q["cid"],
            q["physical_cid"],
            q["caller"],
            q["t"],
            q["T"],
            q["block"],
            q["hash"],
            q["amount"],
            s,
            line,
        )
        truth = (r["truth_v"], r["truth_value"])
        assert (
            truth[0] == q["intended_version"]
            and q["find"] == list(truth) == q["current"]
        )
        entry = (
            "future_activity"
            if q["t"] > q["T"]
            else "allowed" if truth[0] else "no_match"
        )
        est = q["estimate"]
        assert entry == error_class(est["error"])
        if entry == "allowed":
            assert (est["version"], est["value"]) == truth and est["emission"] == truth[
                1
            ] * q["amount"]
        else:
            assert (est["version"], est["value"], est["emission"]) == (0, None, None)
        dupe = usedp.get(r["physical_key"]) or useds.get(r["semantic_key"]) or ""
        de.append(
            dict(
                request=q["id"],
                included=not bool(dupe),
                duplicate_of=dupe,
                physical_hit=r["physical_key"] in usedp,
                semantic_hit=r["semantic_key"] in useds,
                physical_key=r["physical_key"],
                semantic_key=r["semantic_key"],
                intent_version=q["intended_version"],
                source_line=line,
            )
        )
        for i, method in enumerate(SURFACES):
            result = truth if i < 2 else (est["version"], est["value"])
            calls.append(
                dict(
                    trace="P4",
                    step=r["step"],
                    query_id=q["id"] + "/" + method,
                    method=method,
                    cid=q["cid"],
                    caller=q["caller"],
                    t=q["t"],
                    T=q["T"],
                    block=q["block"],
                    block_hash=q["hash"],
                    amount=q["amount"],
                    oracle_v=truth[0],
                    oracle_value=truth[1],
                    expected_entry="allowed" if i < 2 else entry,
                    actual_v=result[0],
                    actual_value=result[1],
                    emission_x1e4=None if i < 2 else est["emission"],
                    raw_error="" if i < 2 else est["error"],
                    source_line=line,
                )
            )
        if not dupe:
            rows.append(r)
            usedp[r["physical_key"]] = q["id"]
            useds[r["semantic_key"]] = q["id"]
        endorsed[q["id"]] = r
    assert len(rows) == 14 and len(calls) == 45 and len(de) == 15
    assert [x["duplicate_of"] for x in de if not x["included"]] == [
        "P4-06-allowed-owner"
    ]
    june, aug = endorsed["P4-01-intro-june"], endorsed["P4-03-intro-august"]
    assert [june[x + "_v"] for x in ("R0", "R1", "R2", "R1s")] == [1, 2, 2, 2]
    assert [aug[x + "_v"] for x in ("R0", "R1", "R3", "R1s")] == [0, 1, 1, 0]
    for name, rule, ctrl in (
        ("P4-10-below-floor", "A1", "P4-11-at-floor"),
        ("P4-07-denied-other-org", "A2", "P4-06-allowed-owner"),
    ):
        denied, ok = endorsed[name], endorsed[ctrl]
        assert (
            denied["truth_v"] == 0
            and denied[rule + "_v"] > 0
            and ok["truth_v"] == ok[rule + "_v"] > 0
            and ok["block_hash"] == denied["block_hash"]
        )
    return rows, calls, de, inv, list(seen_states.values())
