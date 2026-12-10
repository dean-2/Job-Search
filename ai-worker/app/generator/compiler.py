import os
import subprocess
from dataclasses import dataclass
from pathlib import Path
from tempfile import TemporaryDirectory


class CompileError(Exception):
    """LaTeX could not produce a bounded PDF."""


@dataclass(frozen=True)
class Compiler:
    executable: str = "pdflatex"
    timeout: int = 10

    def compile(self, source: str) -> tuple[bytes, str]:
        with TemporaryDirectory(prefix="jobpilot-latex-") as temp:
            output = Path(temp)
            (output / "resume.tex").write_text(source, encoding="utf-8")
            env = {
                "PATH": os.environ.get("PATH", os.defpath),
                "HOME": temp,
                "TMPDIR": temp,
                "TEXMFOUTPUT": temp,
                "openin_any": "p",
                "openout_any": "p",
                "shell_escape": "f",
                "SOURCE_DATE_EPOCH": "1767225600",
                "TZ": "UTC",
            }
            try:
                with (output / "console.log").open("wb") as console:
                    subprocess.run(
                        [
                            "prlimit",
                            "--as=402653184",
                            "--cpu=8",
                            "--fsize=8388608",
                            "--nofile=64",
                            "--",
                            self.executable,
                            "--no-shell-escape",
                            "--interaction=nonstopmode",
                            "-halt-on-error",
                            "-file-line-error",
                            "resume.tex",
                        ],
                        cwd=output,
                        env=env,
                        stdout=console,
                        stderr=subprocess.STDOUT,
                        timeout=self.timeout,
                        check=True,
                    )
                pdf = (output / "resume.pdf").read_bytes()
                log = (output / "resume.log").read_text("utf-8", errors="replace")
            except (subprocess.SubprocessError, OSError) as error:
                raise CompileError("latex_compilation_failed") from error
            return pdf, log
