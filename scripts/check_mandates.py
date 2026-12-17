"""Scan mandates/ with the organizers' own rules: identifier shapes against every track's vocabulary."""
import pathlib, re, sys
kit, mandates = pathlib.Path(sys.argv[1]).resolve(), pathlib.Path(sys.argv[2]).resolve()
sys.path.insert(0, str(kit))
from harness.vocabulary import for_track, terms_in
bad = 0
for track in sorted(p.name for p in (kit / "challenges").iterdir() if p.is_dir()):
    banned = set(for_track(track))
    for f in sorted(mandates.glob("*.md")):
        for n, line in enumerate(f.read_text(encoding="utf-8").splitlines(), 1):
            for kind, term in terms_in(line):
                if term in banned:
                    bad += 1; print(f"{track}: {f.name}:{n}: {kind} {term}")
for f in sorted(mandates.glob("*.md")):
    t = f.read_text(encoding="utf-8")
    for field in ("Harness", "Model"):
        if not re.search(rf"^{field}: \S", t, re.M): bad += 1; print(f"{f.name}: no {field}:")
print("mandates:", len(list(mandates.glob('*.md'))), "problems:", bad); sys.exit(bool(bad))
