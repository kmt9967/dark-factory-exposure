#!/usr/bin/env bash
# usage: fill_dispatch.sh <your Band handle> <workspace> <track> <result repository>   Prints the dispatch to send to Lead.
d=$(cd "$(dirname "$0")/.." && pwd)
sed -e "s#{LEAD}#@$1/lead#g;s#{CORE}#@$1/core-builder#g;s#{SURFACE}#@$1/surface-builder#g;s#{OPTIMIZER}#@$1/optimizer#g" \
    -e "s#{GATEKEEPER}#@$1/gatekeeper#g;s#{WS}#$2#g;s#{TRACK}#$3#g;s#{RESULT}#$4#g" "$d/dispatch/dispatch-template.md"
