"""Shared helper: interactive driver for dringg-cli (stdlib only)."""
import json, queue, subprocess, threading, time


class Cli:
    def __init__(self, exe, args=(), env=None):
        self.p = subprocess.Popen([exe, *args], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                  stderr=subprocess.PIPE, text=True, encoding="utf-8", env=env)
        self.lines, self.q, self.err = [], queue.Queue(), []
        self._t = [threading.Thread(target=self._rd, args=(self.p.stdout, True), daemon=True),
                   threading.Thread(target=self._rd, args=(self.p.stderr, False), daemon=True)]
        for t in self._t:
            t.start()

    def _rd(self, f, out):
        for line in f:
            line = line.rstrip("\n")
            if out:
                self.lines.append(line)
                self.q.put(line)
            else:
                self.err.append(line)

    def send(self, cmd):
        self.p.stdin.write(cmd + "\n")
        self.p.stdin.flush()

    def wait(self, pred, timeout=10.0):
        """Return first newly arrived parsed line matching pred."""
        end = time.time() + timeout
        while True:
            left = end - time.time()
            if left <= 0:
                raise TimeoutError("no matching line; got: %s" % self.lines)
            try:
                obj = json.loads(self.q.get(timeout=left))
            except queue.Empty:
                continue
            if pred(obj):
                return obj

    def seen(self, pred, timeout=10.0):
        """Order-independent: match against ALL stdout lines so far, polling until timeout."""
        end = time.time() + timeout
        while True:
            for l in list(self.lines):
                o = json.loads(l)
                if pred(o):
                    return o
            if time.time() > end:
                raise TimeoutError("not seen; got: %s" % self.lines)
            time.sleep(0.05)

    def cmd(self, cmd, timeout=10.0):
        self.send(cmd)
        name = cmd.split()[0]
        return self.wait(lambda o: o.get("type") == "result" and o.get("cmd") == name, timeout)

    def finish(self, timeout=15.0):
        rc = self.p.wait(timeout)
        for t in self._t:
            t.join(2)
        return rc
