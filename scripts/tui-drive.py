#!/usr/bin/env python3
"""Drive a TUI binary inside a pseudo-terminal, for scripts/smoke.sh.

    tui-drive.py <binary> --expect TEXT --keys KEYS [--timeout SECONDS]

Starts the binary on a 160x45 pty, waits until TEXT appears in its output,
sends KEYS one byte at a time and waits for the process to exit. Bytes are
sent separately because a TUI reads keys that arrive together as a single
multi-rune event, which matches no key binding.

Exit code: the binary's own exit code, 124 on timeout, 125 if TEXT never
appeared. The captured output goes to stdout.
"""
import argparse
import fcntl
import os
import pty
import select
import struct
import sys
import termios
import time


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("binary")
    ap.add_argument("--expect", required=True)
    ap.add_argument("--keys", required=True)
    ap.add_argument("--timeout", type=float, default=20.0)
    args = ap.parse_args()

    keys = args.keys.encode().decode("unicode_escape").encode()
    pid, fd = pty.fork()
    if pid == 0:
        os.environ["TERM"] = "xterm-256color"
        os.execv(args.binary, [args.binary])

    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", 45, 160, 0, 0))
    deadline = time.monotonic() + args.timeout
    out = b""
    sent = False
    seen = False
    code = 124

    while time.monotonic() < deadline:
        ready, _, _ = select.select([fd], [], [], 0.1)
        if ready:
            try:
                chunk = os.read(fd, 65536)
            except OSError:
                chunk = b""
            if not chunk:
                break
            out += chunk
        if not seen and args.expect.encode() in out:
            seen = True
        if seen and not sent:
            # Let the first frame settle before typing.
            time.sleep(0.3)
            for b in keys:
                os.write(fd, bytes([b]))
                # Keep reading while typing so frames drawn in response to
                # each key are captured and the pty buffer never fills.
                end = time.monotonic() + 0.15
                while time.monotonic() < end:
                    if select.select([fd], [], [], 0.05)[0]:
                        try:
                            out += os.read(fd, 65536)
                        except OSError:
                            break
            sent = True
        done, status = os.waitpid(pid, os.WNOHANG)
        if done:
            code = os.waitstatus_to_exitcode(status)
            # Drain what the process wrote between the last read and exit.
            while select.select([fd], [], [], 0.2)[0]:
                try:
                    chunk = os.read(fd, 65536)
                except OSError:
                    break
                if not chunk:
                    break
                out += chunk
            break
    else:
        os.kill(pid, 9)
        os.waitpid(pid, 0)

    if code == 124:
        try:
            done, status = os.waitpid(pid, os.WNOHANG)
            if done:
                code = os.waitstatus_to_exitcode(status)
            else:
                os.kill(pid, 9)
                os.waitpid(pid, 0)
        except ChildProcessError:
            pass
    if not seen:
        code = 125

    sys.stdout.buffer.write(out)
    return code


if __name__ == "__main__":
    sys.exit(main())
