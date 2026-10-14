#!/usr/bin/env python3
"""Exercise read-only collectors against isolated real tool instances."""
import json
import os
import pathlib
import shutil
import subprocess
import tempfile
import time
import uuid

ROOT = pathlib.Path(__file__).resolve().parents[1]
BIN = ROOT / "bin/negokeyator"


def run(args, env):
    return subprocess.run([str(a) for a in args], env=env, cwd=ROOT,
                          check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                          text=True, timeout=15).stdout


with tempfile.TemporaryDirectory(prefix="negokeyator-runtime-") as directory:
    tmp = pathlib.Path(directory)
    env = dict(os.environ, XDG_STATE_HOME=str(tmp / "state"))
    env.pop("NVIM", None)
    env.pop("TMUX", None)
    env.pop("TMUX_PANE", None)
    socket = tmp / "nvim.sock"
    editor = subprocess.Popen([
        "nvim", "-u", "NONE", "-i", "NONE", "--headless", "--listen", str(socket),
        "--cmd", "lua vim.keymap.set('n', '<C-k>', function() end, {desc='fixture next error'}); "
                 "vim.keymap.set('i', '<M-N>', function() end, {buffer=0,desc='fixture local completion'})"
    ], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        deadline = time.monotonic() + 5
        while not socket.exists() and time.monotonic() < deadline:
            time.sleep(0.05)
        data = json.loads(run([BIN, "collect", "--nvim-socket", socket], env))
        source = next(s for s in data["sources"] if s["name"] == "nvim")
        assert source["status"] == "live", source
        assert any(b["action"] == "fixture next error" and b["sequence"] == ["ctrl+k"]
                   for b in source["bindings"]), source
        assert any(b["action"] == "fixture local completion" and b["buffer"] != 0
                   for b in source["bindings"]), source
        export = tmp / "state/negokeyator/nvim.json"
        lua = f'dofile({json.dumps(str(ROOT / "integrations/negokeyator.lua"))}).export({json.dumps(str(export))})'
        run(["nvim", "-u", "NONE", "-i", "NONE", "--headless", "--server", socket,
             "--remote-expr", f"luaeval({json.dumps(lua)})"], env)
        assert json.loads(export.read_text())["schema_version"] == 1
        assert export.stat().st_mode & 0o777 == 0o600
        print("ok: live Neovim callback maps, buffer-local maps, and private export")
    finally:
        editor.terminate()
        editor.wait(timeout=5)

    data = json.loads(run([BIN, "collect"], env))
    source = next(s for s in data["sources"] if s["name"] == "nvim")
    assert source["status"] == "saved" and any(b["action"] == "fixture next error"
                                             for b in source["bindings"]), source
    print("ok: stopped-editor fallback retains normalized saved runtime mappings")

    env["PATH"] = str(ROOT / "bin") + os.pathsep + env["PATH"]
    script = 'source "$1"; bindkey -M emacs "^F" fixture-widget; negokeyator-export-zsh'
    run(["zsh", "-f", "-c", script, "zsh", ROOT / "integrations/negokeyator.zsh"], env)
    data = json.loads(run([BIN, "collect"], env))
    source = next(s for s in data["sources"] if s["name"] == "zsh")
    assert source["status"] == "saved"
    fingerprints = [(b["mode"], tuple(b["sequence"])) for b in source["bindings"]]
    assert len(fingerprints) == len(set(fingerprints)), "duplicate keymap aliases"
    assert any(b["action"] == "fixture-widget" and b["sequence"] == ["ctrl+f"]
               and b["mode"] == "main" for b in source["bindings"]), source
    assert (tmp / "state/negokeyator/zsh.json").stat().st_mode & 0o777 == 0o600
    print("ok: current-shell maps, aliases, and private export")

    real_tmux = shutil.which("tmux")
    if real_tmux:
        name = "negokeyator-test-" + uuid.uuid4().hex
        run([real_tmux, "-L", name, "-f", "/dev/null", "new-session", "-d", "-s", "fixture", "/bin/cat"], env)
        try:
            run([real_tmux, "-L", name, "set-option", "-g", "prefix", "C-\\"], env)
            run([real_tmux, "-L", name, "bind-key", "-T", "root", "C-j", "select-pane", "-t", "0"], env)
            wrapper = tmp / "bin"
            wrapper.mkdir()
            command = wrapper / "tmux"
            command.write_text(f'#!/bin/sh\nexec "{real_tmux}" -L "{name}" "$@"\n')
            command.chmod(0o755)
            env["PATH"] = str(wrapper) + os.pathsep + env["PATH"]
            data = json.loads(run([BIN, "collect"], env))
            source = next(s for s in data["sources"] if s["name"] == "tmux")
            assert source["status"] == "live", source
            assert any(b["sequence"] == ["ctrl+j"] and b["mode"] == "root"
                       for b in source["bindings"]), source
            assert any(b["effect"] == "prefix" and b["sequence"] == ["ctrl+\\"]
                       for b in source["bindings"]), source
            print("ok: isolated tmux structured key tables and effective prefix")
        finally:
            run([real_tmux, "-L", name, "kill-server"], env)
