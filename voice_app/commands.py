import json
import subprocess
from dataclasses import dataclass
from typing import Optional


@dataclass
class CommandResult:
    stdout: bytes
    stderr: bytes

    @property
    def text(self) -> str:
        return self.stdout.decode("utf-8", errors="replace").strip()

    def json(self) -> dict:
        return json.loads(self.text or "{}")


def run_command(command: str, payload: bytes, timeout: int = 120) -> CommandResult:
    if not command:
        raise RuntimeError("command provider requires a command")
    completed = subprocess.run(
        command,
        input=payload,
        shell=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        timeout=timeout,
        check=False,
    )
    if completed.returncode != 0:
        stderr = completed.stderr.decode("utf-8", errors="replace").strip()
        raise RuntimeError(stderr or f"command exited with {completed.returncode}")
    return CommandResult(completed.stdout, completed.stderr)
