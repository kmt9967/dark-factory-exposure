#!/usr/bin/env bash
# Prepares a fresh Ubuntu 22.04+/24.04 machine (Codespace, VM or CI runner) to run the factory.
# Holds no credentials: sign in to Band and to Claude Code yourself afterwards.
set -euo pipefail
WS="${WS:-$HOME/factory}"
mkdir -p "$WS/band-work/checks" && cd "$WS"
[ -d starfield-buildathon-2026 ] || git clone -q https://github.com/band-ai/starfield-buildathon-2026
cd starfield-buildathon-2026
PY=$(command -v python3.13 || command -v python3.12 || command -v python3)
"$PY" -c 'import sys; assert sys.version_info >= (3,12), "Python 3.12+ needed"'
[ -x .venv/bin/python ] || "$PY" -m venv .venv
.venv/bin/python -m pip install -q -r harness/requirements.txt
.venv/bin/python -m playwright install --with-deps chromium >/tmp/pw.log 2>&1 || { tail /tmp/pw.log; exit 1; }
cd "$WS"
if ! command -v band >/dev/null; then
  base=https://downloads.band.ai/desktop/latest/linux
  curl -fsSLo /tmp/band-amd64.deb $base/band-amd64.deb
  curl -fsSLo /tmp/jam-amd64.deb  $base/jam-amd64.deb
  sudo apt-get install -y -qq /tmp/band-amd64.deb /tmp/jam-amd64.deb >/tmp/band-apt.log 2>&1 || { tail /tmp/band-apt.log; exit 1; }
fi
command -v claude >/dev/null || curl -fsSL https://claude.ai/install.sh | bash
if [ ! -d band-work/result/.git ]; then
  git init -q -b main band-work/result
  git -C band-work/result config user.name  "factory"
  git -C band-work/result config user.email "factory@example.invalid"
fi
docker version --format 'docker {{.Server.Version}}'
band --version
echo "ready: $WS"
