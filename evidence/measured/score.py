"""Plays fresh quarters against the accepted service and against the starting policy."""
import importlib, json, sys, time
sys.path.insert(0, "."); import held
stage, mine_url, base_url, out = int(sys.argv[1]), sys.argv[2], sys.argv[3], sys.argv[4]
w = importlib.import_module(f"world_{stage}")
profiles = list(getattr(w, "PROFILES", ())) or [None]
SEEDS = [90210000 + stage * 100 + i for i in range(8)]   # fixed before the first run
rows = []
for i, seed in enumerate(SEEDS):
    profile = profiles[i % len(profiles)]
    kw = {} if profile is None else {"profile": profile}
    row = {"stage": stage, "seed": seed, "profile": profile}
    for name, url in (("start", base_url), ("mine", mine_url)):
        http = w.Http(url); t = time.time()
        try:
            played = w.World(w.make_quarter(seed, **kw), http, stage); played.play(); w.audit(played)
            row[name] = played.result.loss
        except Exception as e:
            row[name] = None; row[name + "_error"] = f"{type(e).__name__}: {e}"[:300]
        row[name + "_slowest"] = round(http.slowest, 3); row[name + "_seconds"] = round(time.time() - t)
        http.close()
    row["score"] = held.quarter_score(row["mine"], row["start"]) if row["mine"] is not None and row["start"] else 0
    rows.append(row); print(json.dumps(row), flush=True)
print(f"STAGE {stage} MEAN {sum(r['score'] for r in rows) / len(rows):.1f} over {len(rows)}", flush=True)
json.dump(rows, open(out, "w"), indent=1)
