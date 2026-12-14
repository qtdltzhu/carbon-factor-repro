from itertools import combinations

# Rows describe static abstract states; all listed versions are public and ever approved.
# Slot label, left end, right end (None = unbounded), eligibility label.
SLOTS = {
    "one": ((1, 200, None, "available"),),
    "joined": ((1, 200, 500, "available"), (2, 500, None, "available")),
    "separate": ((1, 200, None, "available"), (2, 500, None, "available")),
    "hold": ((1, 200, None, "available"), (2, 500, None, "withheld")),
    "bounded": ((1, 200, None, "available"), (2, 500, 510, "withheld")),
}

COORDINATES = {
    "a": ("one", "separate", "joined", "joined"),
    "b": ("one", "separate", "separate", "separate", "hold", "bounded"),
    "c": (
        "one",
        "separate",
        "separate",
        "separate",
        "separate",
        "separate",
        "separate",
        "separate",
        "separate",
        "separate",
    ),
}


def overlap_pairs(slots):
    pairs = []
    for (i, a, b, _), (j, c, d, _) in combinations(slots, 2):
        if max(a, c) < min(
            b if b is not None else float("inf"), d if d is not None else float("inf")
        ):
            pairs.append([i, j])
    return pairs


def evaluate(slots, t):
    covered = sorted(
        (v, status) for v, lo, hi, status in slots if lo <= t and (hi is None or t < hi)
    )
    eligible = [v for v, status in covered if status == "available"]
    chosen = covered[-1][0] if covered and covered[-1][1] == "available" else 0
    return eligible, chosen


def model_rows(protocol):
    values = {v["version"]: v["value_x1e4"] for v in protocol["versions"]}
    states, queries, predicate = [], [], []
    for path, layout in COORDINATES.items():
        assert len(layout) == len(protocol["paths"][path])
        for i, (event, ident) in enumerate(zip(protocol["paths"][path], layout)):
            point, slots = protocol["checkpoints"][event], SLOTS[ident]
            stamp = {
                "evidence": "interval_model_only",
                "path": path,
                "event": event,
                "logical_event_number": i,
                "model_T": point["T"],
            }
            pairs = overlap_pairs(slots)
            states.append(
                {**stamp, "state_label": ident, "slots": slots, "conflict_pairs": pairs}
            )
            for j, t in enumerate(point["t"], 1):
                assert t <= point["T"]
                candidates, selected = evaluate(slots, t)
                queries.append(
                    {
                        **stamp,
                        "query_id": f"{event}.{j:02d}",
                        "model_t": t,
                        "legal_candidates": candidates,
                        "output_version": selected,
                        "output_value": values.get(selected, 0),
                    }
                )
            if path == "c" and event == "C5":
                opened = [v for v, _, end, _ in slots if end is None]
                predicate.append(
                    {
                        **stamp,
                        "predicate": "number of unbounded prior intervals <= 1",
                        "open_labels": opened,
                        "holds": len(opened) <= 1,
                        "actual_transaction_attempts": None,
                        "EVM_receipt": None,
                        "next_state_assumption": "The logical snapshot is unchanged if the predicate is false.",
                    }
                )
    return states, queries, predicate
