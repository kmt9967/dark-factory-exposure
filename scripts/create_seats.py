"""Create the factory's seats in Band, one per file in mandates/. Safe to run again: a seat that exists is updated.

usage: python3 scripts/create_seats.py [--workspace ~/factory] [--only lead,optimizer]
Sign in to Band and Claude Code first. This file holds no credentials.
"""
import argparse, json, os, pathlib, re, subprocess, sys
a = argparse.ArgumentParser(); a.add_argument("--workspace", default="~/factory"); a.add_argument("--only", default="")
a.add_argument("--owner", required=True, help="your Band handle, such as alice"); o = a.parse_args()
kit = pathlib.Path(__file__).resolve().parent.parent
ws = pathlib.Path(o.workspace).expanduser().resolve()
only = set(filter(None, o.only.split(",")))
# No seat may speak as its owner, start other agents or touch the account. Each seat may add seats to its own room.
OFF = ("send_as_owner create_hosted_agents manage_agent_runtimes manage_teams create_chats manage_chat_people manage_folders "
       "delete_folders integrations provider_programs routines contacts").split()
ABOUT = {"lead": "Plans, hands off, decides", "core-builder": "Domain core, persistence, API",
         "surface-builder": "Interface and everything a person sees", "optimizer": "Measured quality of decisions",
         "gatekeeper": "Independent checks, accepts or rejects"}

def band(*args, ok=False):
    r = subprocess.run(["band", *args], capture_output=True, text=True)
    if r.returncode and not ok: print("FAILED band", *args[:3], r.stdout[-400:], r.stderr[-600:]); sys.exit(1)
    return r

def save(path, data):
    path.parent.mkdir(parents=True, exist_ok=True); path.write_text(json.dumps(data, indent=2) + "\n")

def seat_settings(handle, name):
    """Per seat, in its own folder: who it is in Git, and no saved memory."""
    return {"env": {"GIT_AUTHOR_NAME": name, "GIT_COMMITTER_NAME": name, "GIT_AUTHOR_EMAIL": f"{handle}@factory.invalid",
                    "GIT_COMMITTER_EMAIL": f"{handle}@factory.invalid", "CLAUDE_CODE_DISABLE_AUTO_MEMORY": "1"}, "autoMemoryEnabled": False}

def owner_rules():
    """For every seat, in the user settings of this dedicated machine. Band owns the command line, so rules cannot go there."""
    path = pathlib.Path.home() / ".claude" / "settings.json"
    data = json.loads(path.read_text()) if path.exists() else {}
    account = [f"Bash({b} {c} *)" for b in ("band", "jam") for c in
               "room agent account accounts init logout reset onboard adopt connect provider experiments runtime".split()]
    data["permissions"] = {"additionalDirectories": [str(ws)],
        "allow": ["Bash", "Read", "Glob", "Grep", f"Edit(/{ws}/**)", "Edit(//tmp/**)"],
        "deny": [f"Edit(/{ws}/starfield-buildathon-2026/**)", "Edit(~/.claude/**)", "Read(~/.claude/.credentials.json)", "Read(~/.jam/**)",
                 "Bash(git push *)", "Bash(gh *)", "Bash(sudo *)", *account, "WebFetch", "WebSearch", "Skill"]}
    data["autoMemoryEnabled"] = False
    save(path, data)

owner_rules()
for f in sorted((kit / "mandates").glob("*.md")):
    handle = f.stem
    if only and handle not in only: continue
    text = f.read_text(encoding="utf-8"); name = re.search(r"^# (.+)$", text, re.M)[1].strip()
    model = re.search(r"^Model: (\S+)", text, re.M)[1]; effort = re.search(r"^Effort: (\S+)", text, re.M)[1]
    home = ws / "seats" / handle; home.mkdir(parents=True, exist_ok=True)
    save(home / ".claude" / "settings.json", seat_settings(handle, name))
    who = f"{o.owner}/{handle}"
    if band("status", "--as", who, ok=True).returncode:
        band("agent", "create", "--name", name, "--handle", handle, "--description", ABOUT.get(handle, name), "--cwd", str(home),
             "--transport", "claude-code-cli", "--runtime-auth", "subscription", "--runtime-model", model, "--runtime-effort", effort,
             "--claude-permission-mode", "dontAsk", "--claude-context-mode", "local_config")
        print("created", who)
    band("runtime", "template", "set", "--as", who, "--runtime-model", model, "--runtime-effort", effort)
    band("agent", "instructions", "set", "--as", who, "--instructions", text)
    band("agent", "access", "set", "--as", who, "--chats", "own", *[x for g in OFF for x in ("--grant", f"{g}=off")])
    band("agent", "skills", "none", "--as", who, ok=True)
    print("ready  ", who, model, effort)
