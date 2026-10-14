#!/usr/bin/env python3
"""Check the real executable in isolated PTYs without touching user config."""
import errno
import fcntl
import os
import pathlib
import pty
import select
import signal
import struct
import subprocess
import sys
import termios
import time

ROOT = pathlib.Path(__file__).resolve().parents[1]
BINARY = pathlib.Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else ROOT / "bin/negokeyator"


def session(args, steps, interrupt=False):
    master, slave = pty.openpty()
    fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 28, 120, 0, 0))
    original = termios.tcgetattr(slave)
    env = dict(os.environ, TERM="xterm-256color", NO_COLOR="1")

    def attach():
        os.setsid()
        fcntl.ioctl(0, termios.TIOCSCTTY, 0)

    ack_read, ack_write = os.pipe()
    wrapper = """
import os, signal, subprocess, sys
child = subprocess.Popen(sys.argv[2:])
signal.signal(signal.SIGTERM, lambda *_: child.send_signal(signal.SIGTERM))
code = child.wait()
print("__NEGOKEYATOR_EXIT__=" + str(code), flush=True)
os.read(int(sys.argv[1]), 1)
sys.exit(code)
"""
    proc = subprocess.Popen([sys.executable, "-c", wrapper, str(ack_read), str(BINARY), *args],
                            cwd=ROOT, env=env, stdin=slave, stdout=slave, stderr=slave,
                            preexec_fn=attach, pass_fds=(ack_read,))
    os.close(ack_read)
    output = bytearray()

    def drain(duration):
        end = time.monotonic() + duration
        while time.monotonic() < end:
            if select.select([master], [], [], 0.03)[0]:
                try:
                    data = os.read(master, 65536)
                    if not data:
                        break
                    output.extend(data)
                    # Reply to startup cursor-position queries like a terminal.
                    if b"\x1b[6n" in data:
                        os.write(master, b"\x1b[1;1R")
                except OSError as exc:
                    if exc.errno != errno.EIO:
                        raise
                    break
    try:
        drain(0.7)
        for payload, delay in steps:
            if payload is not None:
                os.write(master, payload)
            drain(delay)
        if interrupt:
            proc.send_signal(signal.SIGTERM)
        deadline = time.monotonic() + 8
        while b"__NEGOKEYATOR_EXIT__=" not in output and time.monotonic() < deadline:
            drain(0.1)
        assert b"__NEGOKEYATOR_EXIT__=" in output, output[-2000:]
        restored = termios.tcgetattr(slave)
        # Darwin sets PENDIN when cooked input resumes; it is a transient flag.
        original[3] &= ~getattr(termios, "PENDIN", 0)
        restored[3] &= ~getattr(termios, "PENDIN", 0)
        assert restored == original, ("terminal settings were not restored", original, restored, output[-1200:])
        os.write(ack_write, b"x")
        proc.wait(timeout=8)
        if not interrupt:
            assert proc.returncode == 0, output.decode(errors="replace")
        return bytes(output)
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait()
        os.close(ack_write)
        os.close(master)
        os.close(slave)


args = ["--offline", "--snapshot", "testdata/demo.json", "--profile", "herdr"]
output = session(args, [(b"/older", 0.15), (b"\r", 0.1), (b"\r", 0.2), (b"q", 0.1),
                        (b"n", 0.2), (b"?", 0.2), (b"q", 0.1), (b"q", 0.2)])
for text in [b"negokeyator", b"older jump", b"captured", b"controls"]:
    assert text in output, (text, output[-2000:])
print("ok: TUI search, details, context switching, help, and exit restoration")

output = session(["probe", "--seconds", "2"],
                 [(b"\x1b[58;7u\x1b[1;7D\t", 0.8)])
for text in [b"ctrl+alt+:", b"ctrl+alt+left", b"ctrl+i"]:
    assert text in output, (text, output)
print("ok: raw probe decoding and normal terminal restoration")

output = session(["probe", "--enhanced", "--seconds", "30"], [], interrupt=True)
assert b"\x1b[>1u" in output and b"\x1b[<u" in output, output
print("ok: interrupted probe restores terminal and keyboard reporting")

output = session(args, [(b"p", 0.2), (b"\r", 0.4),
                        (b"\x1b[58;7u", 0.2), (None, 10.3), (b"q", 0.2), (b"q", 0.2)])
assert b"KEY TEST OBSERVATIONS" in output and b"ctrl+alt+:" in output, output[-2000:]
print("ok: in-app probe releases input handling and returns observations")
