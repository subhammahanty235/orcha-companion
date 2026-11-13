#!/usr/bin/env python3
"""Keep the SSH tunnel to the model VM open and show live VM and LLM metrics.

    VM_HOST=ubuntu@1.2.3.4 VM_KEY=~/oci-bastion/ssh-key.key python3 ops/vm-monitor.py [--csv metrics.csv]

What it does, every few seconds:
  * Tunnel: forwards localhost:8080 to llama-server on the VM and reconnects
    when it drops (keepalives notice a dead link within ~45 s). If something
    else already listens on 8080, it monitors through that instead.
  * VM: CPU %, load, RAM, llama-server CPU and memory, read from /proc over
    the same SSH connection (no agent on the VM).
  * LLM: health, busy slots, and from llama-server's /metrics (start it with
    --metrics): prompt and generation tokens/s, requests running and waiting,
    KV cache use.

Standard library only. Ctrl-C stops it and closes the tunnel.
"""
import argparse
import csv
import json
import os
import shutil
import signal
import socket
import subprocess
import sys
import time
import urllib.request

PORT = 8080
REMOTE = r"""head -1 /proc/stat; grep -E '^(MemTotal|MemAvailable):' /proc/meminfo; cat /proc/loadavg; nproc;
ps -C llama-server -o pcpu=,rss= | head -1"""


def ssh_base(args):
    sock = os.path.expanduser(f"~/.ssh/cm-orcha-{os.getpid()}")
    return ["ssh", "-i", os.path.expanduser(args.key), "-o", "BatchMode=yes", "-o", "ConnectTimeout=10",
            "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3",
            "-o", f"ControlPath={sock}"], sock


def port_open(port):
    with socket.socket() as s:
        s.settimeout(0.5)
        return s.connect_ex(("127.0.0.1", port)) == 0


class Tunnel:
    """One SSH master connection: carries the port forward and the /proc reads."""

    def __init__(self, args):
        self.args = args
        self.base, self.sock = ssh_base(args)
        self.proc = None
        self.reconnects = 0
        self.forwarding = False

    def alive(self):
        return self.proc is not None and self.proc.poll() is None

    def ensure(self):
        if self.alive():
            return
        if self.proc is not None:
            self.reconnects += 1
        self.forwarding = not port_open(PORT)
        cmd = self.base + ["-M", "-N", "-o", "ExitOnForwardFailure=yes"]
        if self.forwarding:
            cmd += ["-L", f"{PORT}:127.0.0.1:{PORT}"]
        self.proc = subprocess.Popen(cmd + [self.args.host], stdin=subprocess.DEVNULL,
                                     stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        for _ in range(40):  # wait up to ~10 s for the control socket
            if os.path.exists(self.sock) or not self.alive():
                break
            time.sleep(0.25)

    def run(self, command):
        if not self.alive():
            return None
        try:
            r = subprocess.run(self.base + [self.args.host, command], capture_output=True, text=True, timeout=10)
        except subprocess.TimeoutExpired:
            return None  # slow or dead link: skip this sample, keepalives handle the rest
        return r.stdout if r.returncode == 0 else None

    def close(self):
        if self.proc and self.alive():
            self.proc.terminate()
            try:
                self.proc.wait(5)
            except subprocess.TimeoutExpired:
                self.proc.kill()


def http(path, timeout=3):
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{PORT}{path}", timeout=timeout) as r:
            return r.status, r.read().decode()
    except urllib.error.HTTPError as e:
        return e.code, ""
    except Exception:
        return None, ""


def parse_metrics(text):
    out = {}
    for line in text.splitlines():
        if line.startswith("llamacpp:"):
            name, _, value = line.partition(" ")
            try:
                out[name.split(":", 1)[1].split("{")[0]] = float(value)
            except ValueError:
                pass
    return out


def parse_vm(text):
    lines = text.strip().splitlines()
    cpu = [int(x) for x in lines[0].split()[1:]]
    mem = {l.split(":")[0]: int(l.split()[1]) for l in lines[1:3]}
    load = lines[3].split()[:3]
    cores = int(lines[4])
    llama = lines[5].split() if len(lines) > 5 else []
    return {
        "cpu_total": sum(cpu), "cpu_idle": cpu[3] + cpu[4],
        "mem_total_mb": mem["MemTotal"] // 1024, "mem_avail_mb": mem["MemAvailable"] // 1024,
        "load": " ".join(load), "cores": cores,
        "llama_cpu": float(llama[0]) if llama else None, "llama_rss_mb": int(llama[1]) // 1024 if llama else None,
    }


def bar(frac, width=20):
    frac = max(0.0, min(1.0, frac))
    n = round(frac * width)
    return "█" * n + "·" * (width - n)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--host", default=os.environ.get("VM_HOST"), help="user@host (or VM_HOST)")
    ap.add_argument("--key", default=os.environ.get("VM_KEY"), help="SSH private key (or VM_KEY)")
    ap.add_argument("--every", type=float, default=3, help="seconds between samples")
    ap.add_argument("--csv", help="also append every sample to this CSV file")
    args = ap.parse_args()
    if not args.host or not args.key:
        ap.error("set --host and --key (or VM_HOST and VM_KEY)")

    tunnel = Tunnel(args)
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    writer = None
    if args.csv:
        new = not os.path.exists(args.csv)
        f = open(args.csv, "a", newline="")
        writer = csv.writer(f)
        if new:
            writer.writerow(["time", "cpu_pct", "mem_used_mb", "llama_cpu_pct", "busy_slots", "slots",
                             "running", "waiting", "prompt_tps", "gen_tps", "kv_pct"])
    prev_vm, prev_m, prev_t = None, None, None
    try:
        while True:
            tunnel.ensure()
            now = time.time()
            raw = tunnel.run(REMOTE)
            vm = parse_vm(raw) if raw else None
            code, _ = http("/health")
            _, slots_raw = http("/slots")
            mcode, mtext = http("/metrics")
            m = parse_metrics(mtext) if mcode == 200 else None
            try:
                slots = json.loads(slots_raw)
            except ValueError:
                slots = []
            busy = sum(1 for s in slots if s.get("is_processing"))

            cpu_pct = None
            if vm and prev_vm:
                dt = vm["cpu_total"] - prev_vm["cpu_total"]
                if dt > 0:
                    cpu_pct = 100 * (1 - (vm["cpu_idle"] - prev_vm["cpu_idle"]) / dt)
            # Live token rates from the counters; llama-server's own *_seconds
            # gauges are averages since it started.
            prompt_tps = gen_tps = None
            if m and prev_m and prev_t:
                dt = now - prev_t
                prompt_tps = (m.get("prompt_tokens_total", 0) - prev_m.get("prompt_tokens_total", 0)) / dt
                gen_tps = (m.get("tokens_predicted_total", 0) - prev_m.get("tokens_predicted_total", 0)) / dt

            out = [f"\033[H\033[J Orcha VM monitor  {time.strftime('%H:%M:%S')}   (Ctrl-C to stop)\n"]
            state = "up" if tunnel.alive() else "DOWN, reconnecting"
            via = "this monitor" if tunnel.forwarding else "another process"
            out.append(f" Tunnel   {state}  (port {PORT} via {via}, reconnects: {tunnel.reconnects})")
            out.append(f" Model    {'ok' if code == 200 else ('loading' if code == 503 else 'UNREACHABLE')}")
            if vm:
                used = vm["mem_total_mb"] - vm["mem_avail_mb"]
                out.append("")
                out.append(f" CPU      {bar((cpu_pct or 0) / 100)} {cpu_pct or 0:5.1f}%   {vm['cores']} cores, load {vm['load']}")
                out.append(f" RAM      {bar(used / vm['mem_total_mb'])} {used / 1024:5.1f} / {vm['mem_total_mb'] / 1024:.1f} GB")
                if vm["llama_cpu"] is not None:
                    out.append(f" llama    {vm['llama_cpu']:5.0f}% CPU (avg since start), {vm['llama_rss_mb'] / 1024:.1f} GB RSS")
                else:
                    out.append(" llama    llama-server process not found")
            out.append("")
            if slots:
                out.append(f" Slots    {busy} busy / {len(slots)}   " + " ".join("■" if s.get("is_processing") else "□" for s in slots))
            if m:
                out.append(f" Requests {m.get('requests_processing', 0):.0f} running, {m.get('requests_deferred', 0):.0f} waiting")
                out.append(f" Prompt   {prompt_tps or 0:6.1f} tok/s now   {m.get('prompt_tokens_seconds', 0):6.1f} tok/s avg")
                out.append(f" Generate {gen_tps or 0:6.1f} tok/s now   {m.get('predicted_tokens_seconds', 0):6.1f} tok/s avg")
                if "kv_cache_usage_ratio" in m:
                    out.append(f" KV cache {bar(m['kv_cache_usage_ratio'])} {100 * m['kv_cache_usage_ratio']:5.1f}%")
                out.append(f" Totals   {m.get('prompt_tokens_total', 0):.0f} prompt, {m.get('tokens_predicted_total', 0):.0f} generated tokens")
            else:
                out.append(" Tokens   /metrics is off: restart llama-server with --metrics for token rates")
            print("\n".join(out), flush=True)

            if writer:
                r = lambda v: "" if v is None else round(v, 1)
                writer.writerow([time.strftime("%Y-%m-%dT%H:%M:%S"), r(cpu_pct),
                                 vm and vm["mem_total_mb"] - vm["mem_avail_mb"], vm and vm["llama_cpu"], busy, len(slots),
                                 m and m.get("requests_processing"), m and m.get("requests_deferred"),
                                 r(prompt_tps), r(gen_tps), m and r(100 * m.get("kv_cache_usage_ratio", 0))])
                f.flush()
            if vm:
                prev_vm = vm
            if m:
                prev_m, prev_t = m, now
            time.sleep(args.every)
    except KeyboardInterrupt:
        pass
    finally:
        tunnel.close()
        print("\nstopped; tunnel closed")


if __name__ == "__main__":
    if not shutil.which("ssh"):
        sys.exit("ssh not found")
    main()
