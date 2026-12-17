#!/usr/bin/env bash
# Clean start for a run: no saved agent memory, no notes or sessions from practice, an empty result repository.
# Nothing is deleted. Everything from earlier runs moves to ~/archive/<time>.
#   bash scripts/fresh.sh <track>     then create a NEW room in Band whose only agent is Lead
set -euo pipefail
track=${1:?track}; ws=$HOME/factory; keep=$HOME/archive/$(date -u +%Y%m%d-%H%M%S); mkdir -p "$keep/claude" "$keep/seats"
pgrep -f 'harness run' >/dev/null && { echo "a harness check is still running"; exit 1; }
[ -d "$ws/band-work" ] && mv "$ws/band-work" "$keep/band-work"
for d in "$ws"/seats/*/; do s=$(basename "$d"); mkdir -p "$keep/seats/$s"; find "$d" -mindepth 1 -maxdepth 1 ! -name .claude -exec mv -t "$keep/seats/$s" {} +; done
for p in "$HOME"/.claude/projects/*factory*; do [ -e "$p" ] && mv "$p" "$keep/claude/"; done
mkdir -p "$ws/band-work/checks" "$ws/band-work/$track-result"; git -C "$ws/band-work/$track-result" init -q -b main
echo "old work kept in $keep"
echo "result repository: $ws/band-work/$track-result, commits: $(git -C "$ws/band-work/$track-result" rev-list --all --count)"
echo "saved memory files: $(find "$HOME/.claude" -path '*/memory/*' -type f 2>/dev/null | wc -l), CLAUDE.md files seats would load: $(find "$HOME/.claude" "$ws" -maxdepth 4 -name 'CLAUDE*.md' -not -path '*/starfield-buildathon-2026/*' 2>/dev/null | wc -l)"
echo "seat folders: $(find "$ws"/seats -mindepth 2 -type f | sed "s|$ws/seats/||" | tr '\n' ' ')"
echo "kit: $(git -C "$ws/starfield-buildathon-2026" rev-parse --short HEAD), changed files: $(git -C "$ws/starfield-buildathon-2026" status --short | wc -l)"
