"""Drive an actual piped installer on a terminal, without network access or Docker."""
import errno
import os
from pathlib import Path
import pty
import re
import select
import subprocess
import tempfile

script = Path("website/docker.sh").resolve()


def terminal(answers):
    # stdin belongs to the shell program; the launcher must read from /dev/tty.
    pid, fd = pty.fork()
    if pid == 0:
        os.execl("/bin/sh", "sh", "-c", 'cat "$1" | sh', "test", str(script))
    output = bytearray()
    try:
        os.write(fd, answers.encode())
        while select.select([fd], [], [], 10)[0]:
            try:
                chunk = os.read(fd, 4096)
            except OSError as error:
                if error.errno != errno.EIO:
                    raise
                break
            if not chunk:
                break
            output.extend(chunk)
        else:
            raise TimeoutError(output.decode())
    finally:
        os.close(fd)
        _, status = os.waitpid(pid, 0)
    return status, output.decode()


with tempfile.TemporaryDirectory() as home:
    root = Path(home, ".qingdun-docker")
    root.mkdir()
    for key in ("QD_ADMIN_PORT", "QD_CHECK_PORT", "DOCKER_HOST", "DOCKER_CONTEXT"):
        os.environ.pop(key, None)
    os.environ.update(HOME=home, PATH=home + os.pathsep + os.environ["PATH"])
    (root / ".bundle-sha256").write_text(re.search("digest='([0-9a-f]{64})'", script.read_text())[1])
    (root / "compose.yaml").touch()
    config = root / ".env"
    settings = "# preserve\nQD_ADMIN_IP=127.0.0.1\n"
    config.write_text(settings + 'export QD_ADMIN_PORT = "9090" # old\nQD_CHECK_PORT=9080\n')
    (root / "waf").write_text('#!/bin/sh\ntest "$1" = docker-console && echo CONSOLE-OK\n')
    docker = Path(home, "docker")
    docker.write_text("""#!/bin/sh
case "$1 $2" in
  'info '*) echo linux ;;
  'context inspect') echo unix:///var/run/docker.sock ;;
  'compose version') echo '2.40.2-desktop.1' ;;
  'compose ps') ;;
  'compose up')
    echo "$QD_ADMIN_PORT $QD_CHECK_PORT $4" >> attempts
    case "$QD_ADMIN_PORT $QD_CHECK_PORT" in
      '9090 '*) echo 'Bind for 0.0.0.0:9090 failed: port is already allocated' >&2; exit 1 ;;
      '19090 '*) echo 'listen tcp 0.0.0.0:19090: bind: address already in use' >&2; exit 1 ;;
      '29090 9080') echo 'Ports are not available: exposing port TCP 127.0.0.1:9080' >&2; exit 1 ;;
      '29090 19080') exit 0 ;;
      *) echo 'bad build' >&2; exit 1 ;;
    esac ;;
  *) exit 1 ;;
esac
""")
    for executable in (docker, root / "waf"):
        executable.chmod(0o700)
    initial = config.read_bytes()
    status, log = terminal("q\n")
    assert status and config.read_bytes() == initial, log
    attempts = root / "attempts"
    attempts.unlink()
    for admin, message in [("65536", "65535"), ("8443", "8443"), ("29091", "bad build")]:
        result = subprocess.run(["sh", script], env=dict(os.environ, QD_ADMIN_PORT=admin),
                                capture_output=True, text=True, timeout=10)
        assert result.returncode and message in result.stderr, result
        assert config.read_bytes() == initial
    assert attempts.read_text() == "29091 9080 --build\n"
    attempts.unlink()
    status, log = terminal("abc\n0\n65536\n9090\n8443\n9080\n\n29090\n29090\n\n")
    assert not status and "CONSOLE-OK" in log, log
    assert "管理端口 9090 已被占用" in log and "检测端口 9080 已被占用" in log
    assert attempts.read_text().splitlines() == [
        "9090 9080 --build", "19090 9080 --no-build", "29090 9080 --no-build", "29090 19080 --no-build"
    ]
    assert config.read_text() == settings + "QD_ADMIN_PORT=29090\nQD_CHECK_PORT=19080\n"
    status, log = terminal("")
    assert not status and "CONSOLE-OK" in log and "已被占用" not in log, log
    # Independent Compose v2 on a host without the Docker CLI plugin.
    standalone = Path(home, "docker-compose")
    standalone.write_text("""#!/bin/sh
case "$1" in
  version) echo "${VERSION:-2.27.1}" ;;
  ps|up) echo "$*" >> standalone.log; exec "$HOME/docker" compose "$@" ;;
  *) exit 1 ;;
esac
""")
    standalone.chmod(0o700)
    status, log = terminal("")
    calls = root / "standalone.log"
    assert not status and not calls.exists(), log  # plugin wins
    docker.write_text(docker.read_text().replace("echo '2.40.2-desktop.1'", "exit 1"))
    status, log = terminal("")
    assert not status and "CONSOLE-OK" in log and "docker-compose" in log, log
    assert calls.read_text().splitlines() == ["ps --status running -q waf", "up -d --build waf"]
    calls.unlink()
    for version in ("1.29.2", "unknown", "2.invalid"):
        result = subprocess.run(["sh", script], env=dict(os.environ, VERSION=version),
                                capture_output=True, text=True, timeout=10)
        assert result.returncode and "Compose v2" in result.stderr and not calls.exists(), result
    print("Launcher port checks passed.")
