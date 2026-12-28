"""Exercise Critty's CLI and TUI in an isolated tmux server without recording."""

import argparse
import concurrent.futures
import json
import os
import re
import shlex
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unicodedata
from collections.abc import Callable
from pathlib import Path
from typing import Any

ROOT: Path
BINARY: Path
TMUX: Path
SERVER: str
WORK: Path
STATE: Path
CONFIG: Path


def configure(root: Path, binary: Path, tmux_binary: Path) -> None:
    global ROOT, BINARY, TMUX, SERVER, WORK, STATE, CONFIG
    ROOT, BINARY, TMUX = root, binary, tmux_binary
    SERVER = root.name
    WORK, STATE, CONFIG = root.resolve() / "work", root / "state", root / "config"


def environment() -> dict[str, str]:
    env = {
        k: v
        for k, v in os.environ.items()
        if not k.startswith(("HERDR_", "HC_TERMINAL_", "TMUX", "CRITTY_"))
    }
    env.update(
        XDG_STATE_HOME=str(STATE),
        XDG_CONFIG_HOME=str(CONFIG),
        PATH=f"{ROOT / 'bin'}:{os.environ.get('PATH', '')}",
        TMUX_TMPDIR=str(ROOT),
        TERM="xterm-256color",
        PWD=str(WORK),
    )
    env.pop("NO_COLOR", None)
    return env


def run(
    args: list[str], check: bool = True, cwd: Path | None = None
) -> subprocess.CompletedProcess[str]:
    env = environment()
    if cwd is not None:
        env["PWD"] = str(cwd)
    return subprocess.run(
        args,
        cwd=cwd or WORK,
        env=env,
        text=True,
        capture_output=True,
        check=check,
        timeout=25,
    )


def tmux(*args: str) -> str:
    return run([str(TMUX), "-L", SERVER, *args]).stdout.strip()


def cli(
    *args: str, check: bool = True, cwd: Path | None = None
) -> subprocess.CompletedProcess[str]:
    return run([str(BINARY), *args], check=check, cwd=cwd)


def wait_until(
    condition: Callable[[], Any], description: str, timeout: float = 20
) -> Any:
    deadline = time.monotonic() + timeout
    interval = 0.02
    while time.monotonic() < deadline:
        value = condition()
        if value:
            return value
        time.sleep(interval)
        interval = min(0.1, interval * 2)
    raise AssertionError(f"timeout: {description}")


def mouse_column(prefix: str) -> int:
    """Return the one-based tmux column after the fixture's text and gutter icons."""
    cells = 0
    for char in prefix:
        if unicodedata.category(char) in ("Mn", "Me", "Cf"):
            continue
        cells += 2 if unicodedata.east_asian_width(char) in ("W", "F") else 1
    return cells + 1


class Round:
    def __init__(
        self,
        name: str,
        args: list[str],
        cwd: Path | None = None,
        binary: Path | None = None,
    ) -> None:
        self.name = name
        self.summary = ROOT / f"{name}.summary.json"
        args = [*args, "--summary", str(self.summary)]
        self.job = ROOT / f"{name}.job.json"
        self.job.write_text(
            json.dumps(
                {
                    "name": name,
                    "args": args,
                    "root": str(ROOT),
                    "binary": str(binary or BINARY),
                    "tmux": str(TMUX),
                    "cwd": str(cwd or WORK),
                }
            )
        )
        self.out = ROOT / f"{name}.stdout"
        self.err = ROOT / f"{name}.stderr"
        self.result = ROOT / f"{name}.exit.json"
        for path in [self.out, self.err, self.result]:
            path.unlink(missing_ok=True)
        command = shlex.join(
            [sys.executable, str(Path(__file__).resolve()), "--child", str(self.job)]
        )
        tmux("new-window", "-t", "scenario", "-n", name, "-c", str(WORK), command)
        self.session = wait_until(self.session_id, f"{name} session")
        self.pane = wait_until(self.tui_pane, f"{name} TUI")
        accept_fixture(self.pane, self.screen, "Comments")
        wait_until(lambda: "Comments" in self.screen(), f"{name} rendered TUI")

    def session_id(self) -> str | None:
        if self.err.exists():
            match = re.search(r"Review session: ([0-9a-f]{12})", self.err.read_text())
            if match:
                return match[1]
        if self.result.exists():
            raise AssertionError(f"launch failed: {self.err.read_text()}")

    def tui_pane(self) -> str | None:
        try:
            panes = tmux(
                "list-panes",
                "-t",
                f"scenario:{self.name}",
                "-F",
                "#{pane_id} #{pane_start_command}",
            ).splitlines()
        except subprocess.CalledProcessError:
            return None
        return next((line.split()[0] for line in panes if "_tui" in line), None)

    def screen(self) -> str:
        # tmux can capture a cursor advance as a literal tab.
        return tmux("capture-pane", "-p", "-t", self.pane).expandtabs()

    def keys(self, *keys: str) -> None:
        tmux("send-keys", "-t", self.pane, *keys)
        if keys[-1] == "Escape":
            # Keep a following key from arriving as an Alt combination.
            self.settle()

    def text(self, text: str) -> None:
        tmux("send-keys", "-l", "-t", self.pane, text)

    def settle(self) -> None:
        """Give input time to take effect before asserting that nothing happened."""
        time.sleep(0.3)

    def wait_screen(self, text: str, description: str) -> str:
        def visible() -> str | None:
            screen = self.screen()
            return screen if text in screen else None

        return wait_until(visible, description)

    def click(self, pattern: str, last: bool = False) -> None:
        def target() -> tuple[int, int] | None:
            rows = list(enumerate(self.screen().splitlines(), 1))
            for y, row in reversed(rows) if last else rows:
                if match := re.search(pattern, row):
                    return mouse_column(row[: match.start()]), y
            return None

        x, y = wait_until(target, f"mouse target {pattern}")
        self.text(f"\x1b[<35;{x};{y}M")
        self.text(f"\x1b[<0;{x};{y}M\x1b[<0;{x};{y}m")

    def comment(
        self, body: str, file: bool = True, expected: str | None = None
    ) -> None:
        if file:
            self.keys("f")
        else:
            self.keys("Escape", "Escape", "j", "Enter")
        self.text(body)
        self.keys("C-s")
        try:
            wait_until(
                lambda: any(c["body"] == (expected or body) for c in self.comments()),
                "comment saved",
                timeout=3,
            )
        except AssertionError:
            print(self.screen(), flush=True)
            print(self.comments(), flush=True)
            raise

    def comments(self) -> list[dict[str, Any]]:
        return json.loads(
            cli("comments", "--session", self.session, "--json", "--all").stdout
        )

    def finish(self, approved: bool) -> dict[str, int]:
        needs_confirmation = approved and any(
            not c.get("resolved") for c in self.comments()
        )
        if approved:
            self.keys("q", "a", "Enter")
        else:
            self.keys("q", "Enter")
        if needs_confirmation:
            wait_until(
                lambda: "Resolve all & approve?" in self.screen(),
                "resolve-all confirmation",
            )
            self.keys("y")
        return self.completed(approved)

    def completed(self, approved: bool | None) -> dict[str, int]:
        code = wait_until(
            lambda: (
                json.loads(self.result.read_text()) if self.result.exists() else None
            ),
            f"{self.name} exited",
        )
        err = self.err.read_text()
        if approved is not None:
            assert code["code"] == 0, (code, err)
            assert f"approved: {str(approved).lower()}" in err, err
            summary = json.loads(self.summary.read_text())
            assert summary["session"] == self.session and summary["round"] >= 1
            assert summary["approved"] == approved
            assert summary["verdict"] in ("approve", "reject", "comment")
            assert summary["comments"] == self.comments()
            assert all("content" not in d for d in summary["attachments"])
        return code

    def directory(self) -> Path:
        entries = json.loads(cli("status").stdout)
        return Path(
            next(e["review_path"] for e in entries if e["key"] == self.session)
        ).parent


def accept_fixture(pane: str, screen: Callable[[], str], ready: str) -> None:
    page = wait_until(
        lambda: (
            visible
            if "Trust this project?" in (visible := screen()) or ready in visible
            else ""
        ),
        "project decision or saved trust",
    )
    if "Trust this project?" in page:
        assert str(WORK.resolve()) in page.replace("\n", ""), page
        tmux("send-keys", "-t", pane, "y")


def child(path: str) -> None:
    job = json.loads(Path(path).read_text())
    configure(Path(job["root"]), Path(job["binary"]), Path(job["tmux"]))
    name = job["name"]
    env = environment()
    directory = Path(job.get("cwd", WORK))
    env["PWD"] = str(directory)
    env["TMUX"] = os.environ["TMUX"]
    env["TMUX_PANE"] = os.environ["TMUX_PANE"]
    if editor := job.get("editor"):
        env["EDITOR"] = shlex.quote(editor)
    with (
        (ROOT / f"{name}.stdout").open("w") as out,
        (ROOT / f"{name}.stderr").open("w") as err,
    ):
        result = subprocess.run(
            [str(BINARY), *job["args"]],
            cwd=directory,
            env=env,
            start_new_session=job.get("no_tty", False),
            stdout=out,
            stderr=err,
            check=False,
        )
    exit_path = ROOT / f"{name}.exit.json"
    pending = exit_path.with_suffix(".tmp")
    pending.write_text(json.dumps({"code": result.returncode}))
    pending.replace(exit_path)


def report(message: str) -> None:
    print(f"PASS {message}", flush=True)


def reboot_review() -> None:
    config = CONFIG / "critty" / "config.toml"
    original = config.read_text()
    executable = ROOT / "reboot-entrypoint"
    replacement = ROOT / "reboot-replacement"
    override = ROOT / "bin" / "reboot-override"
    default_command = ROOT / "bin" / "critty"
    marker = ROOT / "reboot.pid"
    override_marker = ROOT / "reboot-override.pid"
    for wrapper, output in [(replacement, marker), (override, override_marker)]:
        wrapper.write_text(
            "#!/bin/sh\n"
            f"printf '%s\\n' \"$$\" > {shlex.quote(str(output))}\n"
            f'exec {shlex.quote(str(BINARY))} "$@"\n'
        )
        wrapper.chmod(0o700)
    executable.symlink_to(BINARY)
    try:
        config.write_text(original + "\nline_numbers = true\n")
        review = Round("reboot", ["review", "plan.md"], binary=executable)

        def has_numbers() -> re.Match[str] | None:
            return re.search(r"│\s+1\s+.*Release plan", review.screen())

        wait_until(has_numbers, "initial line numbers")
        review.keys("f")
        review.wait_screen("Add File Comment", "comment editor")
        review.text("Draft before reboot")
        review.keys("C-x", "C-c")
        review.wait_screen("Exit menu", "exit menu over editor")
        review.keys("C-g")
        review.wait_screen("Draft before reboot", "cancel restores draft")
        pid = tmux("display-message", "-p", "-t", review.pane, "#{pane_pid}")
        config.write_text(
            original.replace("cleanup_on_approve = true", "cleanup_on_approve = false")
            + "\nline_numbers = false\n"
        )
        executable.unlink()
        executable.symlink_to(replacement)
        review.keys("C-x", "C-c", "r")
        review.wait_screen("Reboot Critty", "Reboot executable field")
        review.keys("Enter")
        restarted_pid = wait_until(
            lambda: marker.exists() and marker.read_text().strip(),
            "reboot followed the original executable link",
        )
        assert restarted_pid == pid
        wait_until(
            lambda: "Draft before reboot" in review.screen() and not has_numbers(),
            "reboot restored the draft and loaded changed configuration",
        )
        marker.unlink()
        review.keys("C-x", "C-c", "r")
        review.wait_screen("Reboot Critty", "subsequent Reboot dialog")
        review.keys("Enter")
        restarted_pid = wait_until(
            lambda: marker.exists() and marker.read_text().strip(),
            "subsequent reboot retained the original executable link",
        )
        assert restarted_pid == pid
        review.wait_screen("Draft before reboot", "draft after another reboot")
        review.keys("C-x", "C-c", "r")
        review.wait_screen("Reboot Critty", "editable executable field")
        review.keys("C-x", "h")
        review.text("/missing/critty")
        review.keys("Enter")
        review.wait_screen("finding executable", "invalid executable remains editable")
        review.keys("C-x", "h")
        review.text("reboot-ov")
        review.wait_screen("reboot-override", "PATH executable completion")
        review.keys("Tab")
        review.wait_screen("> reboot-override", "accepted executable completion")
        review.keys("Enter")
        restarted_pid = wait_until(
            lambda: override_marker.exists() and override_marker.read_text().strip(),
            "reboot used the edited executable path",
        )
        assert restarted_pid == pid
        review.wait_screen("Draft before reboot", "draft after selecting executable")
        override_marker.unlink()
        default_command.symlink_to(override)
        review.keys("C-x", "C-c", "r")
        review.wait_screen("Reboot Critty", "Reboot dialog before clearing the field")
        review.keys("C-x", "h", "C-w")
        review.wait_screen("default from PATH", "empty executable explains its source")
        review.wait_screen("> critty", "default command shown in the empty field")
        review.keys("Enter")
        restarted_pid = wait_until(
            lambda: override_marker.exists() and override_marker.read_text().strip(),
            "reboot with the default command on PATH",
        )
        assert restarted_pid == pid
        review.wait_screen("Draft before reboot", "draft after rebooting from PATH")
        assert not review.result.exists(), "reboot ended the blocking review client"
        review.keys("C-s")
        wait_until(review.comments, "rebooted comment saved")
        review.keys("Q")
        review.wait_screen("Exit menu", "Q opens Exit menu")
        review.keys("y")
        review.wait_screen("Overall comment (optional)", "normal Submit flow")
        review.keys("a", "Enter")
        review.wait_screen("Resolve all & approve?", "confirm approval")
        review.keys("y")
        review.completed(True)
        assert json.loads(review.summary.read_text())["round"] == 1
        report(
            "Exit menu reboots through the original link or a PATH command, restores drafts, and keeps the client waiting"
        )
    finally:
        config.write_text(original)
        executable.unlink()
        replacement.unlink()
        override.unlink()
        default_command.unlink(missing_ok=True)


def tree_review() -> None:
    project = WORK / "tree-project"
    root = project / "docs"
    root.mkdir(parents=True)
    source = root / "policy.txt"
    source.write_text("Policy in the index.\n")
    run(["git", "init", "-q"], cwd=project)
    run(["git", "add", "docs/policy.txt"], cwd=project)
    source.write_text("Policy in the working tree.\n")
    (root / "chapter.txt").write_text("Search this chapter.\n")
    (root / "lookup.txt").write_text("Look up this note.\n")
    (root / "first-pin.txt").write_text("First pinned file.\n")
    (root / "second-pin.txt").write_text("Second pinned file.\n")
    story = WORK / "tree-story.md"
    story.write_text("# Review map\n\n- @chapter.txt#L1\n")
    for flag in ("--scope=all", "--diff=-"):
        rejected = cli("review", "--tree", str(root), flag, check=False)
        assert rejected.returncode != 0 and "--tree" in rejected.stderr, rejected
    rejected = cli("review", "--tree", str(root), "--summary", str(source), check=False)
    assert rejected.returncode != 0 and "would overwrite" in rejected.stderr, rejected
    assert source.read_text() == "Policy in the working tree.\n"

    round = Round(
        "tree-review",
        [
            "review",
            "--tree",
            "tree-project/docs",
            "--focus",
            "tree-project/docs/policy.txt",
            "--story",
            str(story),
            "--pin",
            "first-pin.txt",
            "--pin",
            "second-pin.txt",
        ],
    )
    round.wait_screen("Policy in the working tree.", "tree review uses live source")
    round.wait_screen("Review map", "tree review displays the attached Story")
    round.keys("Enter")
    round.text("Why does this policy apply?")
    round.keys("C-s")
    thread = wait_until(
        lambda: next(
            (c for c in round.comments() if c["body"] == "Why does this policy apply?"),
            None,
        ),
        "tree review saved the line question",
    )
    assert thread["path"] == "policy.txt" and thread["start_line"] == 1, thread
    assert thread["anchor"] == "Policy in the working tree." and thread["ask_ai"], (
        thread
    )
    round.keys("s", "n", "Enter")
    round.wait_screen("Search this chapter.", "Story opens an unvisited tree file")
    round.keys("C-x", "/")
    round.text("Look up this note")
    round.keys("Enter")
    round.wait_screen("lookup.txt", "tree review project search hit")
    round.keys("Down", "Down", "Down")
    round.wait_screen("1 Look up this note.", "tree review previews the search hit")
    round.keys("Enter")
    round.comment("Who maintains this note?")
    round.finish(False)
    assert (
        f"Prompt your AI with this to continue: /critty-tree-review {round.session}"
        in round.out.read_text()
    )

    cli(
        "comment",
        "--session",
        round.session,
        "--reply-to",
        thread["id"],
        "--author",
        "AI",
        "Policy explanation.",
    )
    source.write_text("New heading.\nPolicy in the working tree.\n")
    resumed = Round(
        "tree-review-resume", ["sessions", "resume", round.session], cwd=project
    )
    resumed.wait_screen("Policy explanation.", "tree review displays the agent reply")
    entries = json.loads(cli("sessions", "--all", "--json").stdout)
    saved = next(e for e in entries if e["key"] == resumed.session)
    review_json = json.loads(Path(saved["review_path"]).read_text())
    assert {"first-pin.txt", "second-pin.txt"}.issubset(
        review_json["critty_state"]["tree_pins"]
    )
    thread = next(c for c in resumed.comments() if c["id"] == thread["id"])
    assert thread["start_line"] == 2 and not thread.get("drifted"), thread
    resumed.keys("q", "a", "Up")
    resumed.text("That answered my question. Done.")
    resumed.keys("C-s", "Enter")
    resumed.wait_screen("Resolve all & approve?", "tree review keeps the selected Approve verdict")
    resumed.keys("y")
    resumed.completed(True)
    assert any(c["body"] == "That answered my question. Done." for c in resumed.comments())
    report(
        "tree review reads the worktree and resumes discussions with remapped lines and agent replies"
    )


def directory_view_to_tree_review() -> None:
    root = WORK / "directory-view"
    root.mkdir()
    initial = root / "intro.txt"
    initial.write_text("Initial document.\n")
    source = root / "guide.txt"
    source.write_text("Target document.\nSecond line.\nQuestion belongs here.\n")
    name = "directory-view"
    job = ROOT / f"{name}.job.json"
    job.write_text(
        json.dumps(
            {
                "name": name,
                "args": ["view", str(root), "--focus", str(initial)],
                "root": str(ROOT),
                "binary": str(BINARY),
                "tmux": str(TMUX),
            }
        )
    )
    pane = tmux(
        "new-window",
        "-d",
        "-P",
        "-F",
        "#{pane_id}",
        "-t",
        "scenario",
        "-n",
        name,
        shlex.join(
            [sys.executable, str(Path(__file__).resolve()), "--child", str(job)]
        ),
    )

    def screen() -> str:
        return tmux("capture-pane", "-p", "-t", pane)

    def focused_third_line(visible: str) -> bool:
        return bool(re.search(r"\b3:\d+\b", visible.splitlines()[1]))

    accept_fixture(pane, screen, "Initial document.")
    wait_until(lambda: "Initial document." in screen(), "directory view opens the file")
    assert "Tree review" not in screen()
    tmux("send-keys", "-t", pane, "P", "C-x", "/")
    wait_until(lambda: "Find" in screen(), "directory view opens Search")
    tmux("send-keys", "-l", "-t", pane, "Target document")
    tmux("send-keys", "-t", pane, "Enter")
    wait_until(lambda: "L1" in screen(), "Search finds the second file")
    tmux("send-keys", "-t", pane, "Down", "Down", "Down")
    wait_until(
        lambda: any(
            "Target document." in row.split("│")[1]
            for row in screen().splitlines()
            if row.startswith("│")
        ),
        "Search previews the second file",
    )
    tmux("send-keys", "-t", pane, "Enter", "M-g")
    wait_until(lambda: "Go to line" in screen(), "go to line opens in the second file")
    tmux("send-keys", "-t", pane, "3", "Enter")
    wait_until(lambda: focused_third_line(screen()), "viewer focuses the third line")
    tmux("send-keys", "-t", pane, "C-x", "C-q")
    wait_until(
        lambda: "Tree review" in (visible := screen())
        and focused_third_line(visible)
        and "intro.txt" in visible.splitlines()[2],
        "same pane enters tree review at the cursor with the viewer pin",
    )
    tmux("send-keys", "-t", pane, "Enter")
    tmux("send-keys", "-l", "-t", pane, "What is this line for?")
    tmux("send-keys", "-t", pane, "C-s")
    wait_until(
        lambda: "What is this line for?" in screen(),
        "tree review shows the line comment",
    )
    tmux("send-keys", "-t", pane, "q", "Enter")
    result = ROOT / f"{name}.exit.json"
    wait_until(result.exists, "switched review exits")
    out = (ROOT / f"{name}.stdout").read_text()
    match = re.search(
        r"Prompt your AI with this to continue: /critty-tree-review ([0-9a-f]{12})", out
    )
    assert json.loads(result.read_text())["code"] == 0 and match, out
    comments = json.loads(
        cli("comments", "--session", match[1], "--json", "--all").stdout
    )
    assert [(c["path"], c["start_line"], c["anchor"]) for c in comments] == [
        ("guide.txt", 3, "Question belongs here."),
    ], comments
    report("a non-Git directory view switches in place and preserves the focused file and source line")


def finish_prompt_errors() -> None:
    project = WORK / "finish-prompts"
    project.mkdir()
    (project / "guide.md").write_text("# Guide\n\nReview this paragraph.\n")
    settings = CONFIG / "critty" / "config.d" / "prompts.toml"
    settings.parent.mkdir(parents=True, exist_ok=True)
    settings.write_text(
        'cleanup_on_approve = false\n'
        '[prompts]\n'
        'on_finish_unresolved = "file:missing.md"\n'
        'on_finish_approved = "inline:{{if eq .total_count 2}}'
        '{{index .files_with_comments 0}}{{end}}"\n'
    )
    round = Round("finish-prompt-errors", ["review", "guide.md"], cwd=project)
    diagnostics = round.err.read_text()
    assert "on_finish_unresolved" in diagnostics and "missing.md" in diagnostics
    assert "on_finish_approved" not in diagnostics, diagnostics
    round.wait_screen("finish prompt on_finish_unresolved", "startup prompt diagnostic")
    round.comment("Keep this thread unresolved until submission works.")
    round.keys("q", "BTab")
    round.text("Keep the overall draft too.")
    round.keys("C-s", "a", "Enter")
    round.wait_screen("Resolve all & approve?", "resolve-all confirmation")

    capture = ROOT / "finish-prompt-terminal.log"
    tmux("pipe-pane", "-t", round.pane, f"cat > {shlex.quote(str(capture))}")
    round.keys("y")
    round.wait_screen("error calling index", "prompt fails with the real review data")
    wait_until(
        lambda: capture.exists() and b"\x07" in capture.read_bytes(),
        "BEL emitted when submission fails",
    )
    entries = json.loads(cli("status", cwd=project).stdout)
    review_path = Path(next(e["review_path"] for e in entries if e["key"] == round.session))
    saved = json.loads(review_path.read_text())
    state = saved["critty_state"]
    assert not state.get("finished") and not state.get("verdict"), state
    assert state["review_comment_draft"] == "Keep the overall draft too."
    comments = round.comments()
    assert len(comments) == 1 and not comments[0].get("resolved"), comments
    assert not round.summary.exists() and not round.result.exists()

    settings.write_text(
        'cleanup_on_approve = false\n'
        '[prompts]\n'
        'on_finish_approved = "inline:Approved with {{.total_count}} comments."\n'
    )
    round.keys("Enter")
    round.wait_screen("Resolve all & approve?", "approval confirmation after retry")
    round.keys("y")
    round.completed(True)
    output = round.out.read_text()
    assert "Approved with 2 comments." in output
    assert "Keep the overall draft too." in output
    settings.unlink()
    report("finish prompt diagnostics and BEL preserve the review until a corrected prompt is submitted")


def commit_range_comments() -> None:
    project = WORK / "commit-range"
    project.mkdir()
    run(["git", "init", "-q"], cwd=project)
    run(["git", "config", "user.name", "Reviewer"], cwd=project)
    run(["git", "config", "user.email", "reviewer@example.com"], cwd=project)
    run(["git", "commit", "--allow-empty", "-qm", "Base"], cwd=project)
    path = project / "note.txt"
    for subject, line in [("Introduce note", "Historical content"), ("Revise note", "Final content")]:
        path.write_text(line + "\n")
        run(["git", "add", "note.txt"], cwd=project)
        run(["git", "commit", "-qm", subject], cwd=project)
    sha = run(["git", "rev-parse", "HEAD~1"], cwd=project).stdout.strip()
    review = Round("commit-range", ["review", "--scope=HEAD~2..HEAD"], cwd=project)
    tmux("resize-pane", "-t", review.pane, "-x", "100", "-y", "38")
    review.keys("C")
    review.wait_screen("Introduce note", "commit picker opens from the full range")
    review.keys("Home", "Enter")
    review.wait_screen("M-n/M-p switch commit", "newest commit loaded and focused")

    def file_row() -> int:
        return next((i for i, row in enumerate(review.screen().splitlines()) if "Final content" in row), -1)

    original = wait_until(lambda: max(0, file_row()), "file below the commit panel")
    review.keys("|")
    try:
        review.wait_screen("C-c/C-g cancel", "resize instructions")
        review.keys("C-n")
        wait_until(
            lambda: file_row() == original + 1, "commit border moved down one row"
        )
        review.keys("C-c")
        wait_until(lambda: file_row() == original, "cancel restored the commit border")
    except AssertionError:
        print(f"File row before resize: {original}, now: {file_row()}", flush=True)
        print(review.screen(), flush=True)
        raise
    review.keys("M-n")
    review.wait_screen("commit " + sha, "M-n selects older commit")
    review.keys("End", "M-o")
    review.keys("Enter")
    review.text("Keep the original wording.")
    review.keys("C-s")
    wait_until(lambda: bool(review.comments()), "commit comment saved")
    head = run(["git", "rev-parse", "HEAD"], cwd=project).stdout.strip()
    base = run(["git", "rev-parse", "HEAD~2"], cwd=project).stdout.strip()
    short = run(["git", "rev-parse", "--short", "HEAD"], cwd=project).stdout.strip()
    older = run(["git", "rev-parse", "--short", "HEAD~1"], cwd=project).stdout.strip()
    try:
        review.keys("C", "Home", "Space")
        review.wait_screen(short + "-" + older, "inclusive commit range selected")
        review.keys("C-s")
        # The picker shows the range before its diff replaces the single commit.
        review.wait_screen("Final content", "combined commit diff loaded")
        review.wait_screen("M-n/M-p switch commit", "combined commit log focused")
        review.keys("n")
        review.wait_screen("commit " + sha, "next entry in the saved range")
        review.keys("Home", "/")
        review.text("Introduce note")
        wait_until(
            lambda: re.search(r"I-search in Commit: Introduce note +\(1/1\)", review.screen()),
            "commit log search match",
        )
        review.keys("C-x", "Down")
        wait_until(
            lambda: re.search(r"I-search in Contents: Introduce note", review.screen()),
            "moving down carries the commit search into the contents",
        )
        review.keys("C-x", "Up")
        wait_until(
            lambda: re.search(r"I-search in Commit: Introduce note +\(1/1\)", review.screen()),
            "moving up searches the commit log again",
        )
        review.keys("Enter")
        wait_until(lambda: "I-search:" not in review.screen(), "commit log search closed")
        # Open the exact added line through its comment gutter.
        review.click(r" (?=Final content)")
        review.wait_screen("Add Comment (line 1)", "range comment editor opened")
    except AssertionError:
        print(review.screen(), flush=True)
        raise
    review.text("Keep the combined change.")
    review.keys("C-s")
    wait_until(lambda: len(review.comments()) == 2, "range comment saved")
    review.keys("C", "End", "Space", "Enter")
    review.wait_screen("Historical content", "single commit restores old-side text")
    review.keys("c", "Enter")
    review.text("Review this commit on its own.")
    review.keys("C-s")
    wait_until(lambda: len(review.comments()) == 3, "same-head comparisons retain separate comments")
    review.keys("C", "Space", "C-s")
    review.wait_screen("all ▾", "saving an empty range returns to all")
    review.finish(False)
    comments = json.loads(review.summary.read_text())["comments"]
    historical, = [c for c in comments if c["commit_sha"] == sha]
    assert historical["start_line"] == 1 and historical["anchor"] == "Historical content"
    same_head = [c for c in comments if c["commit_sha"] == head]
    assert len(same_head) == 2
    combined, = [c for c in same_head if "commit_base" in c]
    assert combined["commit_base"] == base and combined["anchor"] == "Final content"
    assert base in review.out.read_text()
    report("single and combined commit diffs submit comments with the original revisions and lines")


def interrupted_reply() -> None:
    (WORK / "draft-review.md").write_text("# Draft review\n")
    first = Round("draft-comment", ["review", "draft-review.md"])
    first.comment("Check this file.")
    first.finish(False)
    # `f` edits a comment written in the current round, so reply in the next.
    initial = Round("draft-reply", ["sessions", "resume", first.session])
    initial.keys("f")
    initial.wait_screen("Add Reply", "reply editor is open")
    initial.text("Draft reply")
    drafts = initial.directory() / "drafts"

    def saved(body: str) -> bool:
        return any(
            json.loads(p.read_text())["Body"] == body for p in drafts.glob("*.json")
        )

    wait_until(lambda: saved("Draft reply"), "reply checkpoint before process loss")
    entries = json.loads(cli("status").stdout)
    pid = next(e["pid"] for e in entries if e["key"] == initial.session)
    assert pid > 1
    os.kill(pid, signal.SIGKILL)
    initial.completed(None)
    crashed = Round("draft-after-crash", ["sessions", "resume", initial.session])
    crashed.wait_screen("Draft reply", "process loss restores the reply editor")
    crashed.text(" continued")
    wait_until(
        lambda: saved("Draft reply continued"), "reply checkpoint before pane loss"
    )
    tmux("kill-pane", "-t", crashed.pane)
    crashed.completed(None)
    resumed = Round("draft-reply-resumed", ["sessions", "resume", initial.session])
    resumed.wait_screen("Draft reply continued", "pane loss restores the reply editor")
    assert not resumed.comments()[0].get("replies")
    resumed.text(" after reopening")
    resumed.keys("C-s")
    wait_until(
        lambda: (
            [r["body"] for r in resumed.comments()[0].get("replies", [])]
            == ["Draft reply continued after reopening"]
        ),
        "the recovered reply is saved once",
    )
    resumed.finish(False)
    report(
        "process and pane loss preserve a checkpointed reply until its author saves it"
    )


def project_sessions() -> None:
    project, worktree = WORK / "project", WORK / "project-worktree"
    project.mkdir()
    (project / "code.txt").write_text("prefix\nBase marker\ntail\n")
    for args in [
        ["init", "-qb", "main"],
        ["add", "code.txt"],
        [
            "-c",
            "user.name=Test",
            "-c",
            "user.email=test@example.com",
            "commit",
            "--allow-empty",
            "-qm",
            "base",
        ],
        ["worktree", "add", "--detach", str(worktree)],
    ]:
        run(["git", "-C", str(project), *args])
    (worktree / "plan.md").write_text("# Project plan\n\nSaved worktree content.\n")
    task = json.loads(
        cli(
            "history", "start", "Project review", "--project", "project", cwd=worktree
        ).stdout
    )["task"]["id"]
    first = Round("project-plan", ["plan", "plan.md", "--task", task], cwd=worktree)
    first.comment("Retain feedback while moving between worktrees.")
    cli("sessions", "stop", first.session)
    first.completed(None)

    (worktree / "code.txt").write_text("prefix\nOriginal marker\ntail\n")
    code = Round(
        "project-code",
        ["--unstaged", "--focus", "code.txt:2", "--task", task],
        cwd=worktree,
    )
    code.keys("Enter")
    code.text("Retain this anchor across workspaces.")
    code.keys("C-s")
    wait_until(
        lambda: any(c.get("anchor") == "Original marker" for c in code.comments()),
        "focused anchor saved",
    )
    cli("sessions", "stop", code.session)
    code.completed(None)
    (worktree / "note.md").write_text("# Saved standalone document\n")
    document = Round(
        "project-document", ["review", "note.md", "--task", task], cwd=worktree
    )
    document.comment("Retain document feedback.")
    cli("sessions", "stop", document.session)
    document.completed(None)

    listing = json.loads(cli("sessions", "--directory", str(project), "--json").stdout)
    assert len(listing) == 3 and first.session in {s["key"] for s in listing}, listing
    assert listing[0]["project_name"] == "project" and listing[0]["git_common_dir"]
    table = cli("sessions", "--directory", str(project)).stdout
    assert str(worktree) not in table and "PROJECT" in table, table
    cli("history", "finish", task, "--action", "keep", cwd=worktree)
    run(["git", "-C", str(project), "worktree", "remove", "--force", str(worktree)])
    assert not worktree.exists()

    resumed = Round(
        "project-resumed",
        ["sessions", "resume", first.session],
        cwd=project,
    )
    tmux("resize-pane", "-t", resumed.pane, "-x", "100")
    resumed.wait_screen(
        "Saved worktree content", "saved plan restored after source removal"
    )
    assert (
        resumed.comments()[0]["body"]
        == "Retain feedback while moving between worktrees."
    )
    resumed.keys("q", "c", "Enter")
    resumed.completed(False)
    summary = json.loads(resumed.summary.read_text())
    assert summary["cwd"] == str(worktree.resolve())
    assert summary["workdir"] == str(project.resolve())
    assert shlex.split(summary["next_command"])[-1] == str(project / "plan.md")

    (project / "code.txt").write_text(
        "prefix\ninserted\nCompletely unrelated replacement\ntail\n"
    )
    resumed_code = Round(
        "project-code-resumed",
        ["sessions", "resume", code.session, "--focus", "code.txt"],
        cwd=project,
    )
    tmux("resize-pane", "-t", resumed_code.pane, "-x", "100")
    resumed_code.wait_screen(
        "Completely unrelated replacement", "Git review reads current checkout"
    )
    comments = resumed_code.comments()
    assert any(
        c["body"] == "Retain this anchor across workspaces." and c.get("drifted")
        for c in comments
    ), comments
    resumed_code.keys("q", "c", "Enter")
    resumed_code.completed(False)

    resumed_doc = Round(
        "project-document-resumed",
        ["sessions", "resume", document.session],
        cwd=project,
    )
    tmux("resize-pane", "-t", resumed_doc.pane, "-x", "100")
    resumed_doc.wait_screen(
        "Saved standalone document", "missing document uses saved source"
    )
    resumed_doc.wait_screen("source file unavailable", "saved source is labeled")
    (project / "note.md").write_text("# Recreated standalone document\n")
    resumed_doc.keys("F5")
    resumed_doc.wait_screen(
        "Recreated standalone document", "Reload switches to the current file"
    )
    resumed_doc.keys("q", "c", "Enter")
    resumed_doc.completed(False)

    (project / "updated.md").write_text("# Project plan\n\nCaller revision content.\n")
    updated = Round(
        "project-plan-revision",
        ["plan", "--session", first.session, "updated.md"],
        cwd=project,
    )
    tmux("resize-pane", "-t", updated.pane, "-x", "100")
    updated.wait_screen("Caller revision content", "plan revision read from caller")
    assert updated.session == first.session
    updated.keys("D", "Down", "Enter")
    updated.wait_screen("Saved worktree content", "round diff shows the submitted plan")
    updated.keys("D", "Up", "Enter")
    wait_until(lambda: "Saved worktree content" not in updated.screen(), "all shows the current plan")
    updated.keys("q", "c", "Enter")
    updated.completed(False)
    another = WORK / "project-another-worktree"
    run(["git", "-C", str(project), "worktree", "add", "--detach", str(another)])
    relocated = Round(
        "project-plan-another", ["sessions", "resume", first.session], cwd=another
    )
    tmux("resize-pane", "-t", relocated.pane, "-x", "100")
    relocated.wait_screen(
        "Caller revision content", "another worktree reuses the saved plan"
    )
    relocated.keys("q", "c", "Enter")
    relocated.completed(False)
    listing = json.loads(cli("sessions", "--directory", str(project), "--json").stdout)
    saved = next(s for s in listing if s["key"] == first.session)
    assert saved["task"] == task and saved["cwd"] == str(worktree.resolve())
    assert saved["workdir"] == str(another.resolve())
    report(
        "removed worktrees retain plan/document snapshots, current Git inputs, drifted comments, task identity, and further workspace resumes"
    )


def verify_terminal_caret(pane: str, screen: Callable[[], str]) -> None:
    def cursor() -> str:
        return tmux(
            "display-message",
            "-p",
            "-t",
            pane,
            "#{cursor_flag} #{cursor_x} #{cursor_y}",
        )

    tmux("send-keys", "-t", pane, "g", "F7")
    wait_until(lambda: cursor().startswith("1 "), "terminal caret visible")
    _, x, y = map(int, cursor().split())
    tmux("send-keys", "-t", pane, "v", "Right", "C-Space")
    wait_until(
        lambda: cursor() == f"1 {x + 1} {y}" and "Copy text" in screen(),
        "one character selected at the terminal caret",
    )
    # CSI u encoding for Shift+Enter on terminals with extended key reporting.
    tmux("send-keys", "-l", "-t", pane, "\x1b[13;2u")
    wait_until(lambda: cursor().startswith("0 "), "Shift+Enter hides the terminal caret")


def transient_views() -> None:
    root = ROOT / "dry-view"
    work, state, config = root / "work", root / "state", root / "config"
    for directory in [work, state / "tcrit", config / "tcrit"]:
        directory.mkdir(parents=True)
    (config / "tcrit" / "config.json").write_text('{"author":"Legacy"}')
    (state / "tcrit" / "sentinel").write_text("keep old data")
    env = environment()
    env.update(XDG_STATE_HOME=str(state), XDG_CONFIG_HOME=str(config))
    for args in [
        ["init", "-q", "-b", "view-branch"],
        ["config", "user.name", "Test"],
        ["config", "user.email", "test@example.com"],
        ["commit", "--allow-empty", "-qm", "Initial commit"],
    ]:
        subprocess.run(["git", *args], cwd=work, env=env, check=True)
    note = work / "notes.md"
    note.write_text("# Notes\n\nOriginal content.\n")
    subprocess.run(["git", "add", "notes.md"], cwd=work, env=env, check=True)
    subprocess.run(["git", "commit", "-qm", "base"], cwd=work, env=env, check=True)
    note.write_text(
        "# Notes\n\nChanged content.\n- [ ] Confirm\n\n[Linked guide](guide.md#details)\n"
    )
    subprocess.run(["git", "add", "notes.md"], cwd=work, env=env, check=True)

    def snapshot() -> dict[str, tuple[int, bytes]]:
        return {
            str(path.relative_to(root)): (path.stat().st_mtime_ns, path.read_bytes())
            for directory in [work, state, config]
            for path in directory.rglob("*")
            if path.is_file()
        }

    form = work / "form.md"
    form.write_text(
        "# Questionnaire\n\n- [ ] Confirm demo <!-- form: id=confirm required -->\n"
    )
    patch = work / "input.diff"
    (work / "guide.md").write_text(
        "# Linked guide\n\n## Details\n\nDestination content.\n"
    )
    patch.write_text(
        subprocess.run(
            ["git", "diff", "--cached"],
            cwd=work,
            env=env,
            text=True,
            capture_output=True,
            check=True,
        ).stdout
    )
    browser = work / "browser"
    folder = browser / "nested"
    folder.mkdir(parents=True)
    (browser / ".obsidian").mkdir()
    (folder / "child.md").write_text("# Directory browser sample\n")
    (folder / "opaque.bin").write_bytes(b"\x00")
    (browser / "last.md").write_text("# Final browser file\n")
    marked = work / "component"
    (marked / "src").mkdir(parents=True)
    (marked / ".project").touch()
    (marked / "src" / "start.md").write_text("# Component notes\n")
    editor = root / "demo-editor"
    editor.write_text(
        "#!/bin/sh\n"
        "exec 3>&1\n"
        "pane_tty=$(tmux display-message -p -t \"$TMUX_PANE\" '#{pane_tty}')\n"
        'test "$(tty <&3)" = "$pane_tty" || exit 1\n'
        "printf '%s' 'Disposable demo comment' > \"$1\"\n"
    )
    editor.chmod(0o700)
    source_editor = root / "source-editor"
    editor_args = root / "source-editor-args"
    editor_content = root / "source-editor-content"
    source_editor.write_text(
        "#!/bin/sh\n"
        '[ "$1" = --help ] && exit 0\n'
        'for file do :; done\n'
        f'printf "%s\\n" "$@" > {shlex.quote(str(editor_args))}\n'
        f'cat "$file" > {shlex.quote(str(editor_content))}\n'
    )
    source_editor.chmod(0o700)
    (config / "critty").mkdir()
    command = [
        str(source_editor),
        "{root}",
        "{file:relative}:{line:0}:{col:1}",
        "{file:basename}",
    ]
    (config / "critty" / "config.toml").write_text(
        'launchers = ["tmux-split"]\nroot_markers = [".project"]\n'
        '[filters.sort-lines]\nlang = ["lines"]\ncommand = ["sort"]\n'
        f'[projects.{json.dumps(str(work))}]\nfence_filters = ["sort-lines"]\n'
        '[keybindings.applications]\na = "Reader"\n'
        f'[applications.Reader]\ncommand = {json.dumps(command)}\ntest = ["true"]\n'
        'chdir = "{file:dirname}"\n'
        'targets = ["language:md", "glob:*.{jpg,jpeg,JPG}"]\n'
    )

    def trust_status(directory: Path) -> str:
        return subprocess.run(
            [str(BINARY), "trust", "--show"],
            cwd=directory,
            env=env,
            capture_output=True,
            text=True,
            check=True,
            timeout=10,
        ).stdout

    assert trust_status(work).startswith("unknown:")
    for directory, decision in [
        (work, "n"),
        (work, "y"),
        (marked, "y"),
        (browser, "y"),
    ]:
        command_line = shlex.join(
            [
                "env",
                f"XDG_CONFIG_HOME={config}",
                f"XDG_STATE_HOME={state}",
                str(BINARY),
                "trust",
            ]
        )
        pane = tmux(
            "new-window",
            "-d",
            "-P",
            "-F",
            "#{pane_id}",
            "-t",
            "scenario",
            "-c",
            str(directory),
            command_line,
        )
        wait_until(
            lambda pane=pane: (
                "Trust this project?" in tmux("capture-pane", "-p", "-t", pane)
            ),
            "explicit project trust confirmation",
        )
        page = tmux("capture-pane", "-p", "-t", pane)
        assert "sort-lines" in page and "preset:obaq" not in page, page
        tmux("send-keys", "-t", pane, decision)
        expected = "trusted:" if decision == "y" else "untrusted:"
        wait_until(
            lambda expected=expected, directory=directory: trust_status(
                directory
            ).startswith(expected),
            "saved trust decision",
        )
        if decision == "n":
            view = shlex.join(
                [
                    "env",
                    f"EDITOR={shlex.quote(str(source_editor))}",
                    f"XDG_CONFIG_HOME={config}",
                    f"XDG_STATE_HOME={state}",
                    str(BINARY),
                    "view",
                    "notes.md",
                ]
            )
            restricted = tmux(
                "new-window",
                "-d",
                "-P",
                "-F",
                "#{pane_id}",
                "-t",
                "scenario",
                "-c",
                str(work),
                view,
            )

            def restricted_screen(pane: str = restricted) -> str:
                return tmux("capture-pane", "-p", "-t", pane)

            wait_until(
                lambda: "Changed content." in restricted_screen(), "restricted view"
            )
            tmux("send-keys", "-t", restricted, "a")
            wait_until(
                lambda: "Restricted project" in restricted_screen(),
                "application blocked",
            )
            assert not editor_args.exists()
            tmux("send-keys", "-l", "-t", restricted, "\x1be")
            wait_until(
                lambda: editor_content.exists() and editor_content.read_text() == note.read_text(),
                "restricted view opens the source in EDITOR",
            )
            assert Path(editor_args.read_text().splitlines()[-1]).resolve() == note.resolve()
            wait_until(lambda: "Close" in restricted_screen(), "restricted viewer restored")
            tmux("send-keys", "-t", restricted, "q")
            wait_until(
                lambda pane=restricted: (
                    pane
                    not in tmux("list-panes", "-a", "-F", "#{pane_id}").splitlines()
                ),
                "restricted view closed",
            )

    before = snapshot()
    # CLI tests cover the flag matrix.  Check one rejected invocation per mode
    # here because the E2E contract is that startup does not mutate user files.
    for prefix in [["view"], ["review", "--demo"]]:
        result = subprocess.run(
            [str(BINARY), *prefix, "--session=unused"],
            cwd=work,
            env=env,
            text=True,
            capture_output=True,
            check=False,
            timeout=10,
        )
        assert result.returncode != 0 and result.stderr, result
        assert snapshot() == before, (
            f"invalid transient invocation changed files: {prefix}"
        )

    for name, args in [
        ("view-git", ["view"]),
        ("view-doc", ["view", "notes.md", "--topic="]),
        ("view-split", ["view", "--launcher=tmux-split", "notes.md:3", "--topic="]),
        ("view-no-tty", ["notes.md:3", "--topic="]),
        ("view-commit", ["view", "--scope=HEAD"]),
        ("implicit-view-doc", ["notes.md:3", "--watch"]),
        ("browse-directory", ["browser", "--project=Sample Vault"]),
        ("browse-subdir", ["view", "browser/nested"]),
        ("browse-marker", ["component/src/start.md:1:3"]),
        ("browse-focus-dir", ["--focus", str(folder.resolve()), "browser"]),
        ("browse-relative", ["view", "--focus", "browser/nested/child.md", "browser/nested"]),
        ("browse-absolute", ["view", "--focus", str(folder / "child.md"), str(folder)]),
        (
            "browse-focus-file",
            ["view", "--focus", "nested/child.md:1:3", "--attachment", "guide.md", "browser"],
        ),
        (
            "browse-focus-pin",
            ["view", "--focus", "guide.md:3", "--attachment", "guide.md", "browser"],
        ),
        (
            "browse-cli-pins",
            ["view", "--pin", "nested/child.md", "--pin", "last.md", "browser"],
        ),
        ("view-patch", ["view", "--diff=input.diff"]),
        ("demo-forms", ["review", "--demo", "--null", "--attachment=form.md"]),
    ]:
        job = root / f"{name}.job.json"
        job.write_text(
            json.dumps(
                {
                    "name": name,
                    "args": args,
                    "root": str(root),
                    "binary": str(BINARY),
                    "tmux": str(TMUX),
                    "editor": str(editor if name.startswith("demo") else source_editor),
                    "no_tty": name == "view-no-tty",
                }
            )
        )
        pane = tmux(
            "new-window",
            "-d",
            "-P",
            "-F",
            "#{pane_id}",
            "-t",
            "scenario",
            "-n",
            name,
            shlex.join(
                [sys.executable, str(Path(__file__).resolve()), "--child", str(job)]
            ),
        )

        launched = name in ("view-split", "view-no-tty")
        if launched:
            source = pane

            def split_pane(source: str = source) -> str | None:
                panes = tmux("list-panes", "-t", source, "-F", "#{pane_id}")
                return next((p for p in panes.splitlines() if p != source), None)

            pane = wait_until(split_pane, "viewer opened in its own split")

        def screen(pane: str = pane) -> str:
            return tmux("capture-pane", "-p", "-t", pane)

        demo = name.startswith("demo")
        control = "Submit" if demo else "Close"
        wait_until(
            lambda control=control: (
                control in (visible := screen()) or "Trust this project?" in visible
            ),
            "trust prompt or transient UI",
        )
        if "Trust this project?" in screen():
            tmux("send-keys", "-t", pane, "Escape")
        wait_until(lambda control=control: control in screen(), "transient UI rendered")
        header = screen().partition(control)[0]
        if launched:
            wait_until(lambda: "Changed content." in screen(), "launched document")
            assert "view-branch" not in "\n".join(screen().splitlines()[:2]), screen()
            assert not (root / f"{name}.exit.json").exists()
        if name in ("view-git", "view-patch", "view-commit"):
            assert re.search(r"[±] diff\b", header), header
        else:
            assert not re.search(r"\b(?:documents?|diff)\b", header), header
        assert snapshot() == before, f"{name}: transient mode wrote files during startup"
        if demo:
            assert "Demo · not saved" not in screen()
            tmux("send-keys", "-t", pane, "M-?")
            wait_until(
                lambda: (
                    "Keyboard Help" in (page := screen())
                    and "Demo · not saved" in page
                    and "Review and forms" in page
                ),
                "demo indication and review controls on the first Help page",
            )
            tmux("send-keys", "-t", pane, "C-v")
            wait_until(
                lambda: (
                    re.search(r"^.{0,2}│.*  ▌", page := screen(), re.MULTILINE)
                    and "Review and forms" not in page
                ),
                "page down in Help with a thumb on the right border",
            )
            tmux("send-keys", "-t", pane, "M-<")
            wait_until(
                lambda: "Review and forms" in screen(), "jump to the top of Help"
            )
            tmux("send-keys", "-t", pane, "/")
            tmux("send-keys", "-l", "-t", pane, "scroll table/formula")
            wait_until(
                lambda: "(1/1)" in screen() and "scroll table/formula" in screen(),
                "search Help for a wrapped shortcut description",
            )
            tmux("send-keys", "-t", pane, "Enter")
            wait_until(lambda: "Keyboard Help" in screen() and "(1/1)" not in screen(), "keep help match")
            tmux("send-keys", "-t", pane, "Escape")
            wait_until(lambda: "Keyboard Help" not in screen(), "Help closed")
            tmux("send-keys", "-t", pane, "n", "Space")
            wait_until(
                lambda: re.search(r"[✓\U000f0132].*Confirm demo", screen()),
                "demo form answered",
            )
            tmux("send-keys", "-t", pane, "f")
            wait_until(
                lambda: "Add File Comment" in screen(), "demo comment editor opened"
            )
            for shortcut in ("C-o", "M-E"):
                tmux("send-keys", "-t", pane, shortcut)
                wait_until(
                    lambda: (
                        "Disposable demo comment" in screen()
                        and "Add File Comment" in screen()
                    ),
                    f"{shortcut} launched the external editor and returned its draft",
                    timeout=5,
                )
                if shortcut == "C-o":
                    tmux("send-keys", "-t", pane, "C-u")
                    wait_until(
                        lambda: "Disposable demo comment" not in screen(),
                        "clear the draft before testing the second shortcut",
                    )
            tmux("send-keys", "-t", pane, "C-s")
            wait_until(
                lambda: (
                    "Disposable demo comment" in screen()
                    and "Add File Comment" not in screen()
                ),
                "demo comment saved in memory",
            )
            assert snapshot() == before, "demo persisted edits"
            tmux("send-keys", "-t", pane, "q")
            wait_until(lambda: "Overall comment" in screen(), "demo Submit opened")
            tmux("send-keys", "-t", pane, "a", "Enter")
            wait_until(
                lambda: "Resolve all & approve?" in screen(),
                "demo approval confirms unresolved comments",
            )
            tmux("send-keys", "-t", pane, "y")
        else:
            if name == "browse-directory":
                wait_until(
                    lambda: (
                        "nested/" in (page := screen())
                        and "Close" in page.splitlines()[0]
                        and "Sample Vault" in page.splitlines()[0]
                        and "Sample Vault" in page.splitlines()[1]
                        and "view-branch" not in page.splitlines()[1]
                    ),
                    "directory viewer shows its root below the top bar",
                )
                assert "child.md" not in screen(), screen()
                tmux("send-keys", "-t", pane, "Tab")
                wait_until(lambda: "Final browser file" in screen(), "Tab skips the collapsed folder")
                tmux("send-keys", "-t", pane, "g", "Down", "Down", "Enter")
                wait_until(lambda: "child.md" in screen(), "open a directory on demand")
                tmux("send-keys", "-l", "-t", pane, "\x1b{")
                wait_until(lambda: "Open in external application?" in screen(), "M-{ reaches the unsupported file")
                tmux("send-keys", "-t", pane, "n", "BTab")
                wait_until(lambda: "Directory browser sample" in screen(), "Shift-Tab continues after cancellation")
                tmux("send-keys", "-l", "-t", pane, "\x1b}")
                wait_until(lambda: "Open in external application?" in screen(), "M-} reaches the unsupported file")
                tmux("send-keys", "-t", pane, "n", "Tab")
                wait_until(lambda: "Final browser file" in screen(), "Tab continues after cancellation")
                tmux("send-keys", "-t", pane, "P", "Up", "Up", "Enter")
                wait_until(
                    lambda: "Directory browser sample" in screen(),
                    "open a preview beside the pinned file",
                )
                tmux("send-keys", "-t", pane, "Tab")
                wait_until(
                    lambda: "Final browser file" in screen(),
                    "Tab returns to the pin across an unsupported file",
                )
            elif name == "browse-marker":
                wait_until(
                    lambda: "Component notes" in screen() and ".project" in screen(),
                    "a marker inside a repository sets the file browser root",
                )
                assert "component" in header and "view-branch" not in header, screen()
                editor_args.unlink(missing_ok=True)
                tmux("send-keys", "-t", pane, "a")
                wait_until(lambda: "a Reader" in screen(), "show the application key")
                assert not editor_args.exists()
                tmux("send-keys", "-t", pane, "a")
                wait_until(
                    lambda: "Opened with Reader" in screen(),
                    "launch the application without Enter",
                )
                assert editor_args.read_text().splitlines() == [
                    str(marked.resolve()),
                    "src/start.md:0:3",
                    "start.md",
                ]
            elif name == "browse-subdir":
                wait_until(lambda: "child.md" in screen(), "open a directory inside a vault")
                assert "last.md" not in screen(), screen()
            elif name == "browse-focus-dir":
                wait_until(lambda: "child.md" in screen() and "last.md" in screen(), "expanded folder and siblings")
                tmux("send-keys", "-t", pane, "Down")
                wait_until(lambda: "Directory browser sample" in screen(), "moving the Files cursor previews its file")
            elif name in ("browse-relative", "browse-absolute"):
                wait_until(lambda: "Directory browser sample" in screen(), "focus a file in its parent directory")
                assert "last.md" not in screen(), screen()
            elif name == "browse-focus-file":
                wait_until(
                    lambda: "Directory browser sample" in screen() and "last.md" in screen(),
                    "focused child in the directory tree",
                )
                tmux("send-keys", "-t", pane, "Tab")
                wait_until(lambda: "Destination content." in screen(), "cycle to the pinned attachment")
            elif name == "browse-focus-pin":
                wait_until(
                    lambda: "Destination content." in screen() and "last.md" in screen(),
                    "focus an external attachment without changing the tree root",
                )
            elif name == "browse-cli-pins":
                wait_until(lambda: "Directory browser sample" in screen(), "open the first CLI pin")
                tmux("send-keys", "-t", pane, "Tab")
                wait_until(lambda: "Final browser file" in screen(), "cycle to the second CLI pin")
                tmux("send-keys", "-t", pane, "s", "N")
                wait_until(lambda: "Directory browser sample" in screen(), "N in Files selects the previous pin")
                tmux("send-keys", "-t", pane, "n")
                wait_until(lambda: "Final browser file" in screen(), "n stays in Files and selects the next pin")
            elif name == "implicit-view-doc":
                wait_until(lambda: "guide.md" in screen(), "file viewer lists siblings")
                assert "view-branch" in screen().splitlines()[1], screen()
            tmux("send-keys", "-t", pane, "Enter", "f", "Space")
            assert "Type your" not in screen(), screen()
            assert snapshot() == before, "view wrote files after edit keys"
            if name in ("view-doc", "view-commit"):
                editor_content.unlink(missing_ok=True)
                tmux("send-keys", "-l", "-t", pane, "\x1be")
                expected = (
                    note.read_text()
                    if name == "view-doc"
                    else "# Notes\n\nOriginal content.\n"
                )
                wait_until(
                    lambda expected=expected: (
                        editor_content.exists() and editor_content.read_text() == expected
                    ),
                    f"{name}: external editor receives the displayed file",
                )
                target = Path(editor_args.read_text().splitlines()[-1])
                if name == "view-commit":
                    assert target.resolve() != note.resolve() and target.name == note.name, target
                    wait_until(
                        lambda target=target: not target.exists(),
                        "temporary commit file removed",
                    )
                else:
                    assert target.resolve() == note.resolve(), target
                wait_until(lambda: "Close" in screen(), "viewer restored after the editor")
                assert snapshot() == before, "opening the editor changed the fixture"
            if name == "view-doc":
                assert "view-branch" not in "\n".join(screen().splitlines()[:2]), screen()
                verify_terminal_caret(pane, screen)
                tmux(
                    "send-keys",
                    "-t",
                    pane,
                    "g",
                    "Down",
                    "Down",
                    "Down",
                    "Down",
                    "Down",
                    "o",
                )
                wait_until(
                    lambda: "Destination content." in screen() and "Back" in screen(),
                    "view follows a local file and heading link",
                )
                tmux("send-keys", "-t", pane, "F7", "v", "M-f")
                wait_until(
                    lambda: "Copy text" in screen() and "Destination content." in screen(),
                    "Meta+f selects a word at the destination",
                )
                tmux("send-keys", "-l", "-t", pane, "\x1bB")
                wait_until(lambda: "Changed content." in screen(), "Meta+B goes back in caret mode")
                tmux("send-keys", "-l", "-t", pane, "\x1bF")
                wait_until(lambda: "Destination content." in screen(), "Meta+F goes forward in caret mode")
                tmux("send-keys", "-t", pane, "F7")
                # Ghostty's default Option+arrows emit word-motion sequences.
                tmux("send-keys", "-l", "-t", pane, "\x1bb")
                wait_until(
                    lambda: "Changed content." in screen() and "Forward" in screen(),
                    "view Back restores the original document",
                )
                tmux("send-keys", "-t", pane, "M-Right")
                wait_until(
                    lambda: "Destination content." in screen(),
                    "view Forward restores the linked document",
                )
                rows = screen().splitlines()
                y, row = next(
                    (y, row) for y, row in enumerate(rows, 1) if "Close" in row
                )
                x = mouse_column(row[: row.index("Close")])
                tmux("send-keys", "-l", "-t", pane, f"\x1b[<0;{x};{y}M\x1b[<0;{x};{y}m")
            else:
                tmux("send-keys", "-t", pane, "q")
        result_path = root / f"{name}.exit.json"
        wait_until(result_path.exists, "transient UI closed")
        assert json.loads(result_path.read_text())["code"] == 0
        assert not (root / f"{name}.stdout").read_text()
        diagnostic = (root / f"{name}.stderr").read_text()
        assert not diagnostic, (name, diagnostic)
        if launched:
            assert pane not in tmux("list-panes", "-a", "-F", "#{pane_id}").splitlines()
        assert snapshot() == before, "transient mode wrote files on exit"
    report(
        "explicit and implicit file views stay read-only; demo edits and submits without review files, exports, or migration"
    )


def scenarios() -> None:
    for path in [WORK, STATE, CONFIG / "tcrit", ROOT / "bin"]:
        path.mkdir(parents=True, exist_ok=True)
    if not (ROOT / "bin" / "tmux").exists():
        (ROOT / "bin" / "tmux").symlink_to(TMUX)
    (CONFIG / "tcrit" / "config.json").write_text(
        json.dumps({"author": "Scenario Reviewer", "cleanup_on_approve": True})
    )
    migrated = cli("status")
    assert json.loads(migrated.stdout) == []
    assert "critty: migrated " in migrated.stderr
    assert (CONFIG / "critty" / "config.toml").is_file()
    assert not (CONFIG / "critty" / "config.json").exists()
    assert not (CONFIG / "tcrit").exists()
    # Once the current path exists, even unusable old data stays unread and quiet.
    (CONFIG / "tcrit").mkdir()
    (CONFIG / "tcrit" / "config.json").write_text("invalid JSON")
    (CONFIG / "critty" / "config.json").write_text("invalid JSON")
    current = cli("status")
    assert json.loads(current.stdout) == []
    assert current.stderr == ""
    report(
        "startup converts old configuration to TOML once; current configuration ignores old data silently"
    )
    (WORK / "plan.md").write_text(
        "# Release plan\n\nDeploy the application.\nConfirm deployment.\n"
    )
    tmux(
        "-f",
        "/dev/null",
        "new-session",
        "-d",
        "-s",
        "scenario",
        "-x",
        "110",
        "-y",
        "38",
        "sleep 600",
    )
    try:
        reboot_review()
        transient_views()
        tree_review()
        directory_view_to_tree_review()
        finish_prompt_errors()
        interrupted_reply()
        project_sessions()
        commit_range_comments()
        image_source = WORK / "attached-image.png"
        shutil.copyfile(
            Path(__file__).resolve().parent.parent / "assets" / "critty-icon.png",
            image_source,
        )
        image_review = Round(
            "image-attachment", ["--null", "--attachment", str(image_source)]
        )
        image_caption = "Image (PNG 512x512 "
        tmux("resize-pane", "-t", image_review.pane, "-x", "100")
        image_review.wait_screen(
            image_caption, "image attachment dimensions without graphics"
        )
        image_review.comment("Keep this image snapshot.")
        saved_images = json.loads(
            (image_review.directory() / "documents.json").read_text()
        )["documents"]
        snapshot = image_review.directory() / saved_images[0]["image"]
        assert snapshot.read_bytes() == image_source.read_bytes()
        image_source.unlink()
        image_review.finish(False)
        resumed_image = Round(
            "image-attachment-resume", ["sessions", "resume", image_review.session]
        )
        tmux("resize-pane", "-t", resumed_image.pane, "-x", "100")
        resumed_image.wait_screen(image_caption, "removed source uses the saved image")
        assert resumed_image.comments()[0]["body"] == "Keep this image snapshot."
        resumed_image.finish(True)
        summary = json.loads(resumed_image.summary.read_text())
        assert summary["attachments"][0]["image"] == saved_images[0]["image"]
        assert "Image snapshot:" in resumed_image.out.read_text()
        assert snapshot.exists(), "approval cleanup removed an unread image"
        report(
            "image attachments retain dimensions, comments, and saved pixels across resume"
        )
        copy_source = 'Before `sample` after.\nLink: [long label](https://example.org/a_(b) "title")'
        (WORK / "copy-text.md").write_text(copy_source + "\n\n```sh\nprintf 'sample'\n```\n")
        copying = Round("copy-text", ["review", "copy-text.md"])
        tmux("resize-pane", "-t", copying.pane, "-x", "100")
        inline_code = "Before ▍sample▋ after."
        copying.wait_screen(inline_code, "inline code rendered for copying")
        y, row = next(
            (y, row)
            for y, row in enumerate(copying.screen().splitlines(), 1)
            if inline_code in row
        )
        x = mouse_column(row[: row.index("sample")])
        copying.text(f"\x1b[<0;{x};{y}M\x1b[<32;{x + 6};{y}M\x1b[<0;{x + 6};{y}m")
        copying.wait_screen("Copy text", "drag selected inline code")
        copying.keys("M-w")
        copying.wait_screen("Copied text", "selected text copied")
        copying.keys("f")
        copying.wait_screen("Add File Comment", "comment editor for copied text")
        copying.keys("C-y", "C-Space", "C-b", "C-@")
        copying.wait_screen("Copy text", "mark selects the final character in the editor")
        copying.text("`")
        copying.keys("C-s")
        wait_until(lambda: copying.comments(), "copied text saved as comment")
        assert copying.comments()[0]["body"] == "`sample`", copying.comments()
        wait_until(
            lambda: "Add File Comment" not in copying.screen(),
            "comment editor closed after save",
        )
        y, row = next(
            (y, row)
            for y, row in enumerate(copying.screen().splitlines(), 1)
            if "Link: long label" in row
        )
        x = mouse_column(row[: row.index("long")])
        copying.text(f"\x1b[<0;{x};{y}M\x1b[<32;{x + 4};{y}M\x1b[<0;{x + 4};{y}m")
        try:
            copying.wait_screen("Copy text", "drag selected part of link label")
        except AssertionError:
            print(copying.screen(), flush=True)
            raise
        copying.keys("Y")
        copying.wait_screen("Copied text", "Y copies a partial link")
        copying.keys("Enter")
        copying.wait_screen("Add Comment (line 2)", "comment editor for partial link")
        copying.keys("C-y", "C-s")
        wait_until(
            lambda: any(
                c["body"] == '[long](https://example.org/a_(b) "title")'
                for c in copying.comments()
            ),
            "partial link source saved as comment",
        )
        wait_until(lambda: "Add Comment (line 2)" not in copying.screen(), "link comment editor closed")
        copying.click("Before")
        copying.keys("M-w")
        copying.wait_screen("Copied text", "current source line copied")
        copying.keys("Enter")
        copying.wait_screen("Add Comment (line 1)", "comment editor for the current line")
        copying.keys("C-y", "C-s")
        wait_until(
            lambda: any(c["body"] == "Before `sample` after." for c in copying.comments()),
            "whole source line saved without display padding",
        )
        wait_until(lambda: "Add Comment (line 1)" not in copying.screen(), "line comment editor closed")
        copying.click("Link:")
        copying.keys("@")
        copying.wait_screen("Copied reference", "reference copied with @")
        copying.keys("f")
        copying.wait_screen("Edit Comment", "the file comment reopens for the reference")
        copying.keys("C-y", "C-s")
        wait_until(
            lambda: any(
                c["body"].endswith("copy-text.md#L2") for c in copying.comments()
            ),
            "file and line reference pasted from the kill ring",
        )
        wait_until(lambda: "Edit Comment" not in copying.screen(), "comment editor closed")
        copying.click("Before")
        for cancel in ("C-c", "C-g"):
            copying.keys("C-Space")
            copying.wait_screen("Selection started", "line selection announced")
            copying.keys("C-n")
            copying.wait_screen("M-w copy", "selection guide replaces the notice as the range grows")
            copying.keys(cancel)
            copying.wait_screen("Selection cleared", f"{cancel} cancels the selection")
            copying.keys("M-g")
            copying.wait_screen("Go to line", "open a dialog before trying the cancel key")
            copying.keys(cancel)
            wait_until(lambda: "Go to line" not in copying.screen(), f"{cancel} closes the dialog")
            copying.click("Before")
        copying.keys("C-Space", "C-@", "C-Space", "C-n", "C-p", "C-n", "Y")
        copying.wait_screen("Copied text", "NUL selects lines and Y copies the source range")
        copying.keys("Enter")
        copying.wait_screen("Add Comment (lines 1-2)", "Emacs selection retains source anchors")
        copying.keys("C-y", "C-s")
        wait_until(
            lambda: any(
                c["body"] == copy_source
                and c["start_line"] == 1
                and c["end_line"] == 2
                for c in copying.comments()
            ),
            "selected source range pasted without Markdown display changes",
        )
        wait_until(
            lambda: "Add Comment (lines 1-2)" not in copying.screen(),
            "selection comment editor closed",
        )
        copying.keys("M-g")
        copying.wait_screen("Go to line", "open source line finder")
        copying.text("4")
        copying.keys("Enter")
        copying.wait_screen("printf", "jumped to the fenced code")
        copying.keys("M-o")
        copying.wait_screen("Copied text", "M-o copies the code block on its opening line")
        copying.keys("C-n", "Enter")
        copying.wait_screen("Add Comment (line 5)", "comment editor for copied code")
        copying.keys("C-y", "C-x", "z")
        copying.wait_screen("Undefined key: C-x z", "unsupported second key is reported")
        copying.keys("C-x", "h")
        copying.wait_screen("Copy text", "C-x h selects the entire comment")
        copying.keys("C-x")
        copying.wait_screen("h select all", "C-x waits for a second key")
        copying.keys("C-g")
        wait_until(
            lambda: "h select all" not in (screen := copying.screen()) and "Copy text" in screen,
            "C-x C-g cancels the prefix and keeps the selection",
        )
        copying.keys("C-g")
        wait_until(lambda: "Copy text" not in copying.screen(), "C-g clears the selected comment")
        copying.keys("C-s")
        wait_until(
            lambda: any(c["body"] == "printf 'sample'" for c in copying.comments()),
            "fenced code body pasted without the fence",
        )
        wait_until(lambda: "Add Comment (line 5)" not in copying.screen(), "comment editor closed")
        copying.keys("C-x", "h", "Enter")
        copying.wait_screen("Add Comment (lines 1-", "C-x h selects the file contents")
        copying.keys("C-g")
        copying.finish(False)
        report(
            "M-w/Y copy source text; C-SPC/C-@ and C-p/C-n select lines; @ copies references; editors retain copy and yank"
        )
        paragraph_source = "**日本語 é first\nsecond**\n\n`code\ncontinued`\n"
        (WORK / "paragraph.md").write_text(paragraph_source)
        paragraph = Round("paragraph-markdown", ["review", "paragraph.md"])
        paragraph.wait_screen("continued", "multiline Markdown rendered")
        screen = paragraph.screen()
        assert "second**" not in screen and "`code" not in screen, screen
        assert "continued`" not in screen, screen
        paragraph.click("second")
        paragraph.keys("Enter")
        paragraph.text("Keep source line anchors.")
        paragraph.keys("C-s")
        wait_until(lambda: paragraph.comments(), "multiline Markdown comment saved")
        assert paragraph.comments()[0]["start_line"] == 2, paragraph.comments()
        assert (WORK / "paragraph.md").read_text() == paragraph_source
        paragraph.click("Resolve")
        wait_until(
            lambda: paragraph.comments()[0].get("resolved"),
            "current-round comment resolved",
        )
        wait_until(
            lambda: "anchors." not in paragraph.screen(),
            "resolved comment folds by default",
        )
        paragraph.keys("q", "c", "Enter")
        paragraph.completed(False)
        report(
            "multiline Markdown keeps Unicode formatting, source text and comment anchors"
        )
        outline_source = "# Outline root\n\n" + "".join(
            f"## Part {i:02}\nBody for part {i:02}.\n\n" for i in range(24)
        )
        outline_source += "```md\n# Not a section\n```\n"
        (WORK / "outline.md").write_text(outline_source)
        outline = Round("markdown-outline", ["review", "outline.md"])
        tmux("resize-pane", "-t", outline.pane, "-x", "90", "-y", "28")
        outline_width = int(
            tmux("display-message", "-p", "-t", outline.pane, "#{pane_width}")
        )
        wait_until(
            lambda: any(
                row.startswith("│")
                and row.endswith("│")
                and len(row.expandtabs(8)) == outline_width
                for row in outline.screen().splitlines()
            ),
            "outline review redrawn after resize",
        )
        wait_until(
            lambda: any(
                "─" in row and "Outline" in row for row in outline.screen().splitlines()
            ),
            "Files shows a Markdown outline",
        )
        outline.click("Part 01", last=True)
        outline.keys("Enter", "Enter")
        outline.text("Heading jump anchor.")
        outline.keys("C-s")
        wait_until(lambda: outline.comments(), "outline jump comment saved")
        assert outline.comments()[0]["start_line"] == 6, outline.comments()
        outline.keys("s", "C-Down", "G")
        outline.wait_screen(
            "Part 23", "outline keyboard navigation reaches the last heading"
        )
        outline.keys("Enter", "Enter")
        outline.text("Last heading anchor.")
        outline.keys("C-s")
        wait_until(lambda: len(outline.comments()) == 2, "last heading comment saved")
        assert outline.comments()[1]["start_line"] == 72, outline.comments()
        assert (WORK / "outline.md").read_text() == outline_source
        outline.finish(False)
        report(
            "Markdown outline mouse and keyboard jumps preserve source comment anchors"
        )
        go_source = (
            "package sample\n\ntype App struct{}\n\n"
            "func (a *App) Run() {\n println(1)\n}\n\nfunc Stop() {}\n"
        )
        (WORK / "outline.go").write_text(go_source)
        go_outline = Round("go-outline", ["review", "outline.go"])
        go_outline.wait_screen("(*App) Run", "Go receiver appears in the outline")
        go_outline.click(r"\(\*App\) Run")
        go_outline.keys("Enter", "Enter")
        go_outline.text("Go method anchor.")
        go_outline.keys("C-s")
        wait_until(lambda: go_outline.comments(), "Go method jump comment saved")
        assert go_outline.comments()[0]["start_line"] == 5, go_outline.comments()
        assert (WORK / "outline.go").read_text() == go_source
        go_outline.finish(False)
        report("Go outline method jump preserves its declaration comment anchor")
        (WORK / "table.md").write_text(
            "| StartColumn | EndColumn |\n| --- | --- |\n| "
            + "left " * 25
            + " | "
            + "filler " * 30
            + "[target](https://hidden.example) |\n"
        )
        table = Round(
            "table-scroll", ["review", "table.md", "--launcher", "tmux-split"]
        )
        tmux("resize-pane", "-t", table.pane, "-x", "60", "-y", "24")
        # The scroll button also exists before the resized frame is drawn.
        wait_until(
            lambda: any(
                len(row) == 60 and row.endswith("╮")
                for row in table.screen().splitlines()
            ),
            "table frame reaches the resized pane's right edge",
        )
        table.wait_screen("▶", "wide table has a horizontal scroll button")
        table.keys("C-s")
        table.text("hidden.example")
        table.wait_screen("target", "search reveals a wrapped link in a hidden column")

        def return_to_first_column(key: str) -> None:
            def move_left() -> bool:
                screen = table.screen()
                if "StartColumn" in screen and "◀" not in screen:
                    return True
                table.keys(key)
                return False

            wait_until(move_left, f"{key} returns the table to its left edge")

        table.keys("Enter")
        return_to_first_column("Left")
        table.keys("l")
        table.wait_screen("◀", "l scrolls the table right")
        return_to_first_column("h")
        table.keys("C-f")
        table.wait_screen("◀", "C-f scrolls horizontally")
        table.keys("C-a")
        table.wait_screen("StartColumn", "C-a returns to the left edge")
        table.keys("C-e")
        wait_until(
            lambda: "◀" in (screen := table.screen()) and "▶" not in screen,
            "C-e reaches the right edge",
        )
        table.keys("^")
        table.wait_screen("StartColumn", "caret returns to the left edge")
        table.keys("$")
        wait_until(
            lambda: "◀" in (screen := table.screen()) and "▶" not in screen,
            "dollar reaches the right edge",
        )
        return_to_first_column("C-b")
        table.click("▶")
        table.wait_screen("◀", "right edge button scrolls the table")
        table.keys("Enter")
        table.wait_screen("Add Comment (line 3)", "scrolled table retains source line")
        table.text("Keep the source line after scrolling.")
        table.keys("C-s")
        wait_until(lambda: table.comments(), "scrolled table comment saved")
        assert table.comments()[0]["start_line"] == 3, table.comments()
        table.finish(False)
        report(
            "wide tables scroll with keys and mouse, reveal hidden search matches, and retain comment anchors"
        )
        marker_job = ROOT / "doctor-marker.job.json"
        marker_job.write_text(
            json.dumps(
                {
                    "name": "doctor-marker",
                    "args": ["doctor", "--json"],
                    "root": str(ROOT),
                    "binary": str(BINARY),
                    "tmux": str(TMUX),
                }
            )
        )
        agent_called = ROOT / "unexpected-agent-call"
        for name in ["claude", "codex"]:
            stub = ROOT / "bin" / name
            stub.write_text(
                f"#!/bin/sh\nprintf invoked > {shlex.quote(str(agent_called))}\nexit 99\n"
            )
            stub.chmod(0o755)
        try:
            tmux(
                "new-window",
                "-t",
                "scenario",
                "-n",
                "doctor-marker",
                "-c",
                str(WORK),
                shlex.join(
                    [
                        sys.executable,
                        str(Path(__file__).resolve()),
                        "--child",
                        str(marker_job),
                    ]
                ),
            )
            wait_until(
                lambda: (ROOT / "doctor-marker.exit.json").exists(),
                "local marker diagnosis completed",
            )
            marker_output = (ROOT / "doctor-marker.stdout").read_text()
            diagnosis = json.loads(marker_output)
            marker = next(
                c for c in diagnosis["checks"] if c["check"] == "terminal/marker"
            )
            assert marker["status"] == "ok", marker
            assert "local marker round trip" in marker["message"], marker
            assert "CRITTY-" not in marker_output, marker_output
            assert not agent_called.exists(), "doctor launched an agent CLI"
        finally:
            for name in ["claude", "codex"]:
                (ROOT / "bin" / name).unlink()
        report("doctor checks a local marker without an agent or JSON contamination")

        patch = WORK / "standalone.diff"
        patch.write_text(
            "diff --git a/standalone.go b/standalone.go\n"
            "--- a/standalone.go\n+++ b/standalone.go\n"
            "@@ -10,3 +20,3 @@\n context\n-old call\n+new call\n tail\n"
        )
        unified_layout = r"Diff:[󰯋▤](?! ?↹)"
        split_layout = r"Diff:[◨]"
        split_glyph = r"(?<=Diff:)[◨]"
        attached_patch = Round(
            "attached-patch", ["--null", "--attachment", str(patch)]
        )
        tmux("resize-pane", "-t", attached_patch.pane, "-x", "120")
        wait_until(
            lambda: re.search(unified_layout, attached_patch.screen()),
            "attached patch defaults to unified",
        )
        attached_patch.keys("D", "S")
        wait_until(
            lambda: re.search(split_layout, attached_patch.screen()),
            "DS enables attached patch splitting",
        )
        wait_until(
            lambda: any(
                "-old call" in row and "+new call" in row
                for row in attached_patch.screen().splitlines()
            ),
            "attached patch deletion and addition share a display row",
        )
        attached_patch.keys("g", "j", "j", "j", "j", "j", "Enter")
        attached_patch.text("Keep the patch document's own source anchors.")
        attached_patch.keys("C-s")
        anchored = wait_until(attached_patch.comments, "patch comment saved")
        assert len(anchored) == 1 and anchored[0]["start_line"] == 6, anchored
        assert not anchored[0].get("side") and anchored[0]["anchor"] == "-old call"
        attached_patch.click(split_glyph)
        wait_until(
            lambda: re.search(unified_layout, attached_patch.screen()),
            "mouse restores attached patch unified",
        )
        assert attached_patch.comments() == anchored
        attached_patch.finish(False)
        report("attached patch splitting retains raw patch comment coordinates")
        formats = Round("diff-formats", [f"--diff={patch}"])
        tmux("resize-pane", "-t", formats.pane, "-x", "100")
        pane_width = int(
            tmux("display-message", "-p", "-t", formats.pane, "#{pane_width}")
        )
        wait_until(
            lambda: any(
                row.startswith("│")
                and row.endswith("│")
                and len(row.expandtabs(8)) == pane_width
                for row in formats.screen().splitlines()
            ),
            "review redrawn at the server's pane width before mouse input",
        )
        formats.click(r"Diff:(?=[󰯋▤])")
        wait_until(
            lambda: re.search(r"Diff:[󰯋▤] ?↹", formats.screen()),
            "mouse disables whitespace-only changes",
        )
        formats.keys("D", "W")
        wait_until(
            lambda: re.search(unified_layout, formats.screen()),
            "DW restores whitespace changes",
        )
        formats.keys("D", "S")
        wait_until(
            lambda: re.search(split_layout, formats.screen()),
            "side-by-side diff without source files",
        )
        formats.keys("g", "j", "Left", "Enter")
        formats.text("Deleted line remains on its original side.")
        formats.keys("C-s")
        saved = wait_until(formats.comments, "old-side comment saved")
        assert saved[0]["side"] == "old" and saved[0]["start_line"] == 11
        formats.click(split_glyph)
        wait_until(
            lambda: re.search(unified_layout, formats.screen()),
            "mouse disables split diff",
        )
        assert formats.comments() == saved
        assert not (WORK / "standalone.go").exists()
        formats.finish(False)
        patch.write_text(patch.read_text().replace("+new call", "+updated call"))
        continued = Round(
            "diff-resumed", ["sessions", "resume", formats.session, f"--diff={patch}"]
        )
        assert continued.session == formats.session
        tmux("resize-pane", "-t", continued.pane, "-x", "100")
        continued.wait_screen(
            "updated call", "replacement diff restored in same session"
        )
        restored = continued.comments()
        assert len(restored) == len(saved)
        for original, current in zip(saved, restored, strict=True):
            for key in ["id", "body", "path", "side", "start_line", "end_line"]:
                assert current.get(key) == original.get(key), (key, original, current)
        continued.keys("q", "c", "Enter")
        continued.completed(False)
        report(
            "standalone patch format switching and resume with replacement diff preserve old-side comments"
        )

        history_task = json.loads(
            cli(
                "history", "start", "Review lifecycle", "--project", "Scenario Project"
            ).stdout
        )["task"]["id"]
        default_approval = Round(
            "default-approval", ["review", "plan.md", "--task", history_task]
        )
        default_approval.keys("q", "Enter")
        default_approval.completed(True)
        report(
            "Submit defaults to Approve when no comments are unresolved; Enter sends it"
        )

        unchanged = Round(
            "unchanged-feedback", ["review", "plan.md", "--task", history_task]
        )
        cli(
            "comment",
            "--session",
            unchanged.session,
            "--author",
            "Scenario Agent",
            "plan.md",
            "Existing feedback.",
        )
        unchanged.keys("q", "BTab")
        unchanged.text("Preserve draft.")
        unchanged.keys("Tab", "a", "Enter")
        wait_until(
            lambda: "Resolve all & approve?" in unchanged.screen(),
            "existing feedback confirmation",
        )
        unchanged.keys("n")
        wait_until(
            lambda: "Resolve all & approve?" not in unchanged.screen(),
            "resolve-all confirmation dismissed",
        )
        assert not unchanged.result.exists(), (
            "declining resolve-all submitted the round"
        )
        assert not any(c.get("resolved") for c in unchanged.comments()), (
            "declining resolved feedback"
        )
        unchanged.wait_screen("Preserve draft", "draft after declining resolve-all")
        unchanged.keys("Enter", "y")
        unchanged.completed(True)
        assert all(c.get("resolved") for c in unchanged.comments())
        report(
            "existing feedback defaults to Approve; declining resolve-all keeps the draft; confirming approves"
        )

        task_sessions = {default_approval.session, unchanged.session}
        assert task_sessions <= {
            session["key"] for session in json.loads(cli("status").stdout)
        }, "task reviews were removed by approval cleanup"
        quiet = json.loads(cli("history", "finish", history_task).stdout)
        assert not quiet["decision_required"] and not quiet["task"]["pruned"]
        assert not quiet.get("maintenance") and quiet["storage"]["bytes"] > 0
        assert not json.loads(cli("history", "usage").stdout)["exceeded"]
        retained = Round("retained-inspection", ["--session", default_approval.session])
        retained.keys("q", "Enter")
        retained.completed(True)
        details = next(
            task
            for task in json.loads(cli("history", "list").stdout)
            if task["id"] == history_task
        )
        assert (
            details["completed_at"] and details["updated_at"] and details["bytes"] > 0
        )
        assert all(
            session["task"] == history_task and not session["ungrouped"]
            for session in json.loads(cli("status").stdout)
            if session["key"] in task_sessions
        )
        assert cli(
            "sessions", "remove", default_approval.session, check=False
        ).returncode
        deferred = json.loads(cli("history", "defer", history_task).stdout)
        assert deferred["deferred_until"] and deferred["deferred_update"]
        copied = json.loads(cli("history", "export", history_task).stdout)["archive"]
        inventory = json.loads(cli("history", "archives", "list").stdout)["archives"]
        assert any(item["path"] == copied and item["bytes"] > 0 for item in inventory)
        cli("history", "archives", "verify", copied)
        cli("history", "archives", "delete", copied)
        assert not Path(copied).exists()
        assert task_sessions <= {
            session["key"] for session in json.loads(cli("status").stdout)
        }, "archive deletion removed live reviews"
        report(
            "completed reviews resume without reopening; member-safe clear, persistent deferral, and archive commands round-trip"
        )
        decision = json.loads(
            cli("history", "finish", history_task, "--action", "ask").stdout
        )
        assert decision["decision_required"] and not decision["task"]["pruned"]
        organized = json.loads(
            cli("history", "finish", history_task, "--action", "archive").stdout
        )
        archive = Path(organized["archive"])
        saved = json.loads((archive / "manifest.json").read_text())
        assert saved["task"]["project"] == "Scenario Project"
        assert "Scenario Project - Review lifecycle" in archive.name
        assert {session["key"] for session in saved["sessions"]} == task_sessions
        assert "Existing feedback" in (archive / "review.md").read_text()
        assert organized["task"]["pruned"]
        assert task_sessions.isdisjoint(
            session["key"] for session in json.loads(cli("status").stdout)
        )
        (CONFIG / "critty" / "config.toml").write_text(
            'author = "Scenario Reviewer"\ncleanup_on_approve = false\n'
        )
        report(
            "task reviews defer approval cleanup; one boundary decision archives both sessions before removing originals"
        )

        warning_task = json.loads(
            cli("history", "start", "Old retained work", "--action", "keep").stdout
        )["task"]["id"]
        cli("history", "finish", warning_task, "--action", "keep")
        receipt = STATE / "critty" / "history" / f"{warning_task}.json"
        record = json.loads(receipt.read_text())
        record["started_at"] = "1999-12-31T00:00:00Z"
        record["completed_at"] = "2000-01-01T00:00:00Z"
        receipt.write_text(json.dumps(record))
        (CONFIG / "critty" / "config.toml").write_text(
            'author = "Scenario Reviewer"\ncleanup_on_approve = false\n'
            "[history]\nmax_bytes = 1\n"
        )
        diagnosis = json.loads(cli("doctor", "--json", check=False).stdout)
        history_checks = {item["check"]: item for item in diagnosis["checks"]}
        assert history_checks["history/age"]["status"] == "warn"
        assert "critty history list" in history_checks["history/age"]["advice"]
        assert not json.loads(receipt.read_text())["pruned"]
        for verdict, action in [("approve", "a"), ("reject", "r"), ("comment", "c")]:
            submission = Round(f"submit-{verdict}", ["review", "plan.md"])
            if verdict == "approve":
                wait_until(
                    lambda current=submission: (
                        "critty: warning: history:" in current.err.read_text()
                    ),
                    "history warning during ordinary review startup",
                )
                warning = submission.err.read_text()
                assert "above max_bytes=1" in warning and "keep_days=30" in warning
                assert "critty-history" in warning
                assert not json.loads(receipt.read_text())["pruned"]
            else:
                assert "critty: warning: history:" not in submission.err.read_text()
            submission.keys("q", "BTab")
            body = f"Overall comment: {verdict}."
            submission.text(body)
            submission.wait_screen("● Comment", "first input selects Comment")
            submission.keys("C-s")
            if verdict == "comment":
                submission.settle()
                assert "● Comment" in submission.screen(), "C-s changed the verdict"
            else:
                submission.keys(action)
                submission.wait_screen(f"● {verdict.title()}", "verdict selected")
            assert not submission.result.exists(), "review ended before Submit"
            submission.keys("Enter")
            submission.completed(verdict == "approve")
            assert f"verdict: {verdict}" in submission.err.read_text()
            assert body in submission.out.read_text()
            saved = json.loads((submission.directory() / "review.json").read_text())
            comments = saved["review_comments"]
            assert len(comments) == 1 and comments[0]["body"] == body, saved
            assert comments[0].get("resolved", False) == (verdict == "approve"), saved
        report(
            "radio selections require Submit and send overall feedback with distinct verdicts"
        )

        overall = Round("overall-resumed", ["sessions", "resume", submission.session])
        overall.keys("}")
        wait_until(
            lambda: "Overall comments" in overall.screen(),
            "overall thread navigation",
        )
        overall.keys("r")
        wait_until(
            lambda: all(c.get("resolved") for c in overall.comments()),
            "overall thread resolution",
        )
        overall.finish(True)
        report(
            "previous overall feedback is visible, reachable with }, and individually resolvable"
        )

        draft = Round("submit-draft", ["review", "plan.md"])
        draft.keys("q", "BTab")
        draft.text("Saved draft.")
        draft.keys("Escape")
        draft.keys("q", "q")
        wait_until(lambda: "Abort review?" in draft.screen(), "abort confirmation")
        draft.keys("n")
        wait_until(lambda: "Abort review?" not in draft.screen(), "abort dismissed")
        assert not draft.result.exists(), "declining abort ended the review"
        wait_until(
            lambda: "Saved draft" in draft.screen(), "draft after declining abort"
        )
        draft.keys("q", "y")
        draft.completed(None)
        assert draft.comments() == [], "draft became submitted feedback"
        resumed_draft = Round("draft-resumed", ["sessions", "resume", draft.session])
        resumed_draft.keys("q")
        wait_until(
            lambda: "Saved draft" in resumed_draft.screen(), "restored overall draft"
        )
        resumed_draft.keys("BTab")
        resumed_draft.text(" Updated draft.")
        resumed_draft.wait_screen("Updated draft", "updated overall draft")
        cli("stop", "--session", draft.session)
        resumed_draft.completed(None)
        externally_resumed = Round(
            "draft-after-stop", ["sessions", "resume", draft.session]
        )
        externally_resumed.keys("q")
        wait_until(
            lambda: "Updated draft" in externally_resumed.screen(),
            "draft after CLI stop",
        )
        externally_resumed.keys("c", "Enter")
        externally_resumed.completed(False)
        assert "Saved draft. Updated draft." in externally_resumed.out.read_text()
        report("overall comment draft survives Back, stop, and same-session resume")

        first = Round("round1", ["review", "plan.md"])
        listed = json.loads(cli("sessions", "--json").stdout)
        active = next(item for item in listed if item["key"] == first.session)
        assert active["running"] and active["status"] == "running", active
        assert cli("sessions", "remove", first.session, check=False).returncode
        first.comment("Add rollback instructions.")
        comment = first.comments()[0]
        with concurrent.futures.ThreadPoolExecutor() as pool:
            futures = [
                pool.submit(
                    cli,
                    "comment",
                    "--session",
                    first.session,
                    "--reply-to",
                    comment["id"],
                    "--author",
                    author,
                    body,
                )
                for author, body in [
                    ("Scenario Agent A", "Preparing rollback."),
                    ("Scenario Agent B", "Checking deployment."),
                ]
            ]
            for future in futures:
                future.result()
        assert len(first.comments()[0]["replies"]) == 2, first.comments()
        first.comment(
            "Keep the deployment explanation.",
            file=False,
            expected="Add rollback instructions.Keep the deployment explanation.",
        )
        comments = first.comments()
        assert len(comments) == 1 and len(comments[0]["replies"]) == 2, comments
        first.finish(False)
        report(
            "document review, concurrent CLI replies, and TUI save preserve all feedback"
        )

        (WORK / "plan.md").write_text(
            "# Release plan\n\nDeploy the application.\nConfirm deployment.\n\nRollback to the previous release if deployment fails.\n"
        )
        second = Round("round2", ["sessions", "resume", first.session])
        assert second.session == first.session
        second.wait_screen("Rollback", "resumed source refreshed")
        second.finish(True)
        assert all(c.get("resolved") for c in second.comments()), second.comments()
        assert json.loads(second.summary.read_text())["round"] == 2
        report(
            "same-session source refresh and approval preserve threads and resolve them"
        )

        stopped = Round("stop", ["review", "plan.md"])
        stopped.comment("Preserve this unfinished review.")
        cli("sessions", "stop", stopped.session)
        stopped.completed(None)
        listed = json.loads(cli("sessions", "--json").stdout)
        inactive = next(item for item in listed if item["key"] == stopped.session)
        assert not inactive["running"] and inactive["status"] == "stopped", inactive
        assert (
            stopped.result.exists() and "approved: true" not in stopped.err.read_text()
        )
        resumed = Round("resume", ["sessions", "resume", stopped.session])
        assert resumed.comments()[0]["body"] == "Preserve this unfinished review."
        resumed.keys("]", "R")
        wait_until(
            lambda: (
                re.search(r"[✅\U000f017f] Resolve", screen := resumed.screen())
                and "Overall comment (optional)" not in screen
            ),
            "resolved thread is visible before the Submit dialog",
        )
        resumed.wait_screen("Overall comment (optional)", "Submit after resolution")
        resumed.keys("y")
        resumed.completed(True)
        report("stop returns without approval; restart retains the saved comment")

        (WORK / "approval.md").write_text(
            "# Local scenario only\n- [ ] Confirm <!-- form: id=confirm required -->\n- [ ] Small <!-- form: id=size value=small -->\n- [ ] Large <!-- form: id=size value=large -->\n- [x] Publish <!-- form: id=publish consent -->\n"
        )
        (WORK / "mouse-approval.md").write_text(
            "# Mouse submission\n- [ ] Viewed <!-- form: id=viewed required -->\n"
        )
        mouse = Round("mouse-submit", ["--null", "--attachment", "mouse-approval.md"])
        floating = (
            tmux("display-message", "-p", "-t", mouse.pane, "#{pane_floating_flag}")
            == "1"
        )
        tmux("resize-pane", "-t", mouse.pane, "-x", "56" if floating else "54")
        assert tmux("display-message", "-p", "-t", mouse.pane, "#{pane_width}") == "54"
        mouse.comment("Existing feedback.")
        mouse.keys("r")
        wait_until(
            lambda: all(c.get("resolved") for c in mouse.comments()),
            "mouse thread resolution",
        )
        mouse.keys("q")
        mouse.click(r"Overall comment \(optional\)")
        mouse.text("Both videos look good!")
        mouse.click(r"[○●] Approve")
        mouse.wait_screen("● Approve", "mouse selects Approve")
        mouse.click(r"Submit RET")
        mouse.wait_screen("Required items must be completed", "required items notice")
        assert not mouse.result.exists(), "missing confirmation allowed approval"
        # The notice opened from Submit's cell; clicking that cell again within
        # the TUI's double-click guard (modalClickGuard) is ignored.
        time.sleep(0.5)
        mouse.click(r"Review r")
        screen = wait_until(
            lambda: screen if re.search(r"[L] +2:\d+", screen := mouse.screen()) else None,
            "Review focuses the first unchecked item",
        )
        assert "Required items must be completed" not in screen, screen
        rows = screen.splitlines()
        viewed_row = next(
            i for i, row in enumerate(rows) if re.search(r"\bViewed\b", row)
        )
        required_row = next(
            i for i, row in enumerate(rows) if re.search(r"\bRequired\b", row)
        )
        assert viewed_row != required_row, screen
        mouse.click(r"\bViewed\b")
        mouse.keys("q")
        mouse.click(r"[○●] Approve")
        mouse.click(r"Submit RET")
        mouse.completed(True)
        assert "Both videos look good!" in mouse.out.read_text()
        report(
            "54-column mouse Approve/Submit: missing confirmation blocks visibly; wrapped confirmation allows retry"
        )

        form = Round(
            "forms",
            [
                "--null",
                "--attachment",
                "approval.md",
                "--result",
                str(ROOT / "form-result.json"),
            ],
        )
        tmux("resize-pane", "-t", form.pane, "-x", "100")
        form.comment("Pending form review thread.")
        form.click(r"0/1 (?:💬|\uea6b)")
        form.keys("r")
        wait_until(
            lambda: all(c.get("resolved") for c in form.comments()),
            "form thread resolution",
        )
        form.click(r"1/1 (?:💬|\uea6b)")
        form.keys("g")
        form.keys("j", "Space", "j", "j", "Space")
        form.keys("q")
        form.click(r"Overall comment \(optional\)")
        wait_until(
            lambda: tmux("display-message", "-p", "-t", form.pane, "#{cursor_flag}") == "1",
            "overall draft editor focused",
        )
        form.text("Keep this form review draft.")
        try:
            form.wait_screen("Keep this form review draft.", "overall draft input")
        except AssertionError:
            print(repr(tmux("capture-pane", "-p", "-t", form.pane)), flush=True)
            raise
        form.click(r"1/1 (?:💬|\uea6b)", last=True)
        wait_until(
            lambda: "Overall comment (optional)" not in form.screen(),
            "thread counter closes the Submit dialog",
        )
        assert not form.result.exists(), "counter click submitted the review"
        form.keys("q", "BTab", "C-s", "Tab", "Tab", "Tab", "Enter")
        wait_until(
            lambda: re.search(r"[L] +5:\d+", form.screen()),
            "Submit counter focuses unchecked consent",
        )
        form.keys("q", "c")
        screen = form.wait_screen("● Comment", "Comment selected")
        assert "Optional items remain unanswered" not in screen
        form.keys("a")
        form.wait_screen("Optional items remain unanswered", "optional items notice")
        form.keys("Escape")
        form.finish(True)
        result = json.loads((ROOT / "form-result.json").read_text())
        assert result["approved"] and result["session"] == form.session, result
        document = result["attachments"][0]
        assert (
            document["answers"]["confirm"]["human"]
            and document["answers"]["size"]["value"] == "large"
        ), result
        assert not any(
            values.get("publish") for values in result["consents"].values()
        ), result
        assert "Keep this form review draft." in form.out.read_text()
        report(
            "header and Submit counters navigate; drafts and human answers export; unchecked consent grants nothing"
        )

        (WORK / "path dirs").mkdir()
        (WORK / "path dirs" / "report.md").write_text("report\n")
        (WORK / "paths.md").write_text(
            '- [ ] Output <!-- form: id=output type=file default="new.md" required -->\n'
            '- [ ] Notes <!-- form: id=where value=notes type=directory default="path dirs/" -->\n'
            '- [ ] Project <!-- form: id=where value=project type=directory default="./" -->\n'
            '- [ ] Copy <!-- form: id=copy checkbox type=file default="path dirs/copy.md" -->\n'
            '- [ ] Source <!-- form: id=source type=file existing default="path dirs/report.md" -->\n'
        )
        paths = Round(
            "path-inputs",
            [
                "--null",
                "--attachment",
                "paths.md",
                "--result",
                str(ROOT / "paths.json"),
            ],
        )

        def wait_path_editor(kind: str, line: int) -> None:
            wait_until(
                lambda: (
                    "Save" in (screen := paths.screen())
                    and re.search(rf"\b{kind}\b", screen)
                    and re.search(rf"[L] +{line}:\d+", screen)
                ),
                f"{kind} editor for line {line}",
            )

        paths.keys("Space")
        wait_path_editor("File", 1)
        paths.wait_screen("File does not exist", "missing leaf notice")
        paths.keys("C-u")
        paths.text("missing/new.md")
        paths.wait_screen("Parent directory does not exist", "missing parent notice")
        paths.keys("C-s", "Space", "C-u")
        paths.text("path dirs/re")
        paths.wait_screen("report.md", "path completion without @")
        paths.keys("Tab")
        paths.wait_screen("path dirs/report.md", "completed path with spaces")
        paths.keys("C-s")
        paths.keys("j", "Space")
        wait_path_editor("Directory", 2)
        paths.keys("C-u")
        paths.text("custom notes/")
        paths.keys("C-s", "j", "Space")
        wait_path_editor("Directory", 3)
        paths.keys("C-s", "k", "Space")
        wait_path_editor("Directory", 2)
        paths.wait_screen("custom notes/", "per-choice path draft")
        paths.keys("Escape")
        paths.keys("j", "j", "Space")
        wait_path_editor("File", 4)
        paths.keys("C-s", "Space", "j", "Space")
        wait_path_editor("File", 5)
        paths.keys("C-u")
        paths.text("missing.md")
        paths.wait_screen("File does not exist", "existing input missing leaf")
        paths.keys("C-s")
        paths.wait_screen("File does not exist", "existing input rejects missing leaf")
        paths.keys("C-u")
        paths.text("missing/source.md")
        paths.keys("C-s")
        paths.wait_screen(
            "Parent directory does not exist", "existing input rejects missing parent"
        )
        paths.keys("C-u")
        paths.text("path dirs/report.md")
        paths.keys("C-s")
        paths.finish(True)
        result = json.loads((ROOT / "paths.json").read_text())
        answers = result["attachments"][0]["answers"]
        assert result["version"] == 3 and result["approved"], result
        assert answers["output"]["value"] == "path dirs/report.md", answers
        assert answers["output"]["human"], answers
        assert answers["source"]["value"] == "path dirs/report.md", answers
        assert answers["source"]["human"], answers
        assert answers["where"]["value"] == "notes", answers
        assert answers["where"]["text"] == "custom notes/", answers
        assert not answers["copy"]["value"] and "text" not in answers["copy"], answers
        assert all("drafts" not in answer for answer in answers.values()), answers
        assert "Interactive form result (version 3)" in paths.out.read_text()
        report(
            "path inputs complete raw names, accept new paths with notices, enforce existing, and export only selected drafts"
        )

        failure = Round(
            "save-failure",
            [
                "--null",
                "--attachment",
                "approval.md",
                "--result",
                str(ROOT / "recovered-result.json"),
            ],
        )
        failure.keys("j", "Space", "j", "j", "j", "Space")
        directory = failure.directory()
        blocker = directory / "result-1.json"
        blocker.mkdir()
        failure.keys("q", "y")
        failure.wait_screen("retry saving", "approval save failed visibly")
        assert not failure.result.exists(), "save failure exited the TUI"
        saved = json.loads((directory / "forms.json").read_text())
        assert saved["attachments"][0]["answers"]["confirm"]["value"], saved
        assert not (ROOT / "recovered-result.json").exists()
        blocker.rmdir()
        failure.keys("y")
        failure.completed(True)
        result = json.loads((ROOT / "recovered-result.json").read_text())
        assert any(values.get("publish") for values in result["consents"].values())
        report(
            "failed approval save keeps TUI and answers; retry exports explicit human consent"
        )

        source = ROOT / "unmanaged"
        source.mkdir()
        (source / "whole.md").write_text("one\ntwo\n")
        (source / ".gitattributes").write_text("* text ident\n")
        prepared = json.loads(
            cli(
                "tmp",
                "prepare",
                "--root",
                str(source),
                "--",
                "whole.md",
                "one.md",
                "two.md",
                ".gitattributes",
                "raw.txt",
                "raw.bin",
            ).stdout
        )
        tree = Path(prepared["tree"])
        (tree / "whole.md").unlink()
        (tree / "one.md").write_text("one\n")
        (tree / "two.md").write_text("two\n")
        (tree / "raw.txt").write_bytes(b"line\r\n$Id: keep $\r\n")
        (tree / "raw.bin").write_bytes(b"\x00\xff\r\n")
        frozen = json.loads(cli("tmp", "snapshot", prepared["id"]).stdout)
        attachment = Path(frozen["attachment"])
        consent_line = next(
            number
            for number, line in enumerate(attachment.read_text().splitlines(), 1)
            if line.startswith("- [ ] ")
            and line.endswith("<!-- form: id=apply consent -->")
        )
        temporary = Round(
            "temporary-tree",
            [
                "--diff",
                frozen["diff"],
                "--attachment",
                str(attachment),
                "--result",
                frozen["result"],
                "--focus",
                f"{attachment}:{consent_line}",
            ],
        )
        temporary.keys("Space")
        temporary.comment("Keep this proposal; confirm in the next round.")
        temporary.finish(False)
        temporary = Round(
            "temporary-tree-approved",
            ["sessions", "resume", temporary.session, "--result", frozen["result"]],
        )
        temporary.finish(True)
        wrong_root = cli(
            "tmp",
            "apply",
            prepared["id"],
            frozen["snapshot"],
            "--root",
            str(WORK),
            "--result",
            frozen["result"],
            check=False,
        )
        assert wrong_root.returncode != 0 and "root differs" in wrong_root.stderr
        assert (source / "whole.md").exists()
        applied = json.loads(
            cli(
                "tmp",
                "apply",
                prepared["id"],
                frozen["snapshot"],
                "--root",
                str(source),
                "--result",
                frozen["result"],
            ).stdout
        )
        assert applied["complete"], applied
        assert not (source / "whole.md").exists()
        assert (source / "one.md").read_text() == "one\n"
        assert (source / "two.md").read_text() == "two\n"
        assert (source / "raw.txt").read_bytes() == b"line\r\n$Id: keep $\r\n"
        assert (source / "raw.bin").read_bytes() == b"\x00\xff\r\n"
        report(
            "temporary tree: split a file through a frozen diff, human consent, and bounded application"
        )

        export = ROOT / "failed-export.json"
        failed_export = Round(
            "export-failure",
            ["--null", "--attachment", "approval.md", "--result", str(export)],
        )
        failed_export.keys("j", "Space")
        directory = failed_export.directory()
        export.mkdir()
        failed_export.keys("q", "y")
        code = failed_export.completed(None)
        assert (
            code["code"] != 0 and "approved: true" not in failed_export.err.read_text()
        )
        saved_result = json.loads((directory / "result-1.json").read_text())
        assert (
            saved_result["approved"]
            and saved_result["session"] == failed_export.session
        )
        assert saved_result["attachments"][0]["answers"]["confirm"]["human"]
        report(
            "failed result export returns nonzero without printing approval and retains the completed result"
        )
        summary_failure = Round("summary-failure", ["review", "plan.md"])
        directory = summary_failure.directory()
        summary_failure.summary.mkdir()
        summary_failure.keys("q", "Enter")
        code = summary_failure.completed(None)
        assert (
            code["code"] != 0
            and "approved: true" not in summary_failure.err.read_text()
        )
        assert directory.exists(), "summary failure cleaned up the review"
        retry = Round("summary-retry", ["sessions", "resume", summary_failure.session])
        retry.keys("q", "Enter")
        retry.completed(True)
        assert json.loads(retry.summary.read_text())["round"] == 2
        report(
            "failed summary export grants no approval; same-session retry saves a fresh result"
        )

        launcher = WORK / "custom launcher"
        launcher.write_text(
            f"#!{sys.executable}\n"
            + """import json
import os
from pathlib import Path
import subprocess
import sys

operation = sys.argv[1]
request = json.load(sys.stdin)
if operation == "check":
    assert os.environ["TMUX_PANE"].startswith("%")
    Path("launcher-check.json").write_text(json.dumps(request))
elif operation == "open":
    assert request == json.loads(Path("launcher-check.json").read_text())
    command = 'tmux set-option -p -t "$TMUX_PANE" remain-on-exit on && exec ' + request["command"]
    pane = subprocess.check_output([
        "tmux", "split-window", "-h", "-d", "-P", "-F", "#{pane_id}",
        "-t", os.environ["TMUX_PANE"], "-c", request["cwd"], command,
    ], text=True).strip()
    print(json.dumps({"pane": pane}))
elif operation == "close":
    Path("launcher-close.json").write_text(json.dumps(request))
    subprocess.run(["tmux", "kill-pane", "-t", request["pane"]], check=True)
"""
        )
        launcher.chmod(0o755)
        custom = Round(
            "custom-launcher",
            [
                "review",
                "plan.md",
                "--launcher",
                "custom:/missing/launcher",
                "--launcher",
                f"custom:{launcher}",
            ],
        )
        custom.finish(True)
        diagnostics = custom.err.read_text()
        assert "unavailable" not in diagnostics
        assert f"launcher: custom:{launcher}\n" in diagnostics
        launch = json.loads(custom.summary.read_text())["launch"]
        assert launch["launcher"] == f"custom:{launcher}"
        assert len(launch["failures"]) == 1
        assert launch["failures"][0]["launcher"] == "custom:/missing/launcher"
        assert launch["failures"][0]["reason"]
        assert "terminal_error" not in launch
        closed = json.loads((WORK / "launcher-close.json").read_text())
        assert closed["pane"] == custom.pane
        assert (
            custom.pane not in tmux("list-panes", "-a", "-F", "#{pane_id}").splitlines()
        )
        drop_in = CONFIG / "critty" / "config.d" / "launchers.toml"
        drop_in.parent.mkdir(exist_ok=True)
        drop_in.write_text(
            "launchers = "
            + json.dumps([f"custom:{launcher}"], ensure_ascii=False)
            + "\n"
        )
        try:
            (WORK / "launcher-check.json").unlink()
            cli_first = Round(
                "launcher-cli-priority", ["review", "plan.md", "--launcher", "mux"]
            )
            cli_first.finish(True)
            assert not (WORK / "launcher-check.json").exists()
            for name, args in [
                ("launcher-config-only", ["review", "plan.md"]),
                (
                    "launcher-config-fallback",
                    ["review", "plan.md", "--launcher", "custom:/missing/launcher"],
                ),
            ]:
                configured = Round(name, args)
                configured.finish(True)
                assert (
                    json.loads((WORK / "launcher-close.json").read_text())["pane"]
                    == configured.pane
                )
                diagnostics = configured.err.read_text()
                assert f"launcher: custom:{launcher}\n" in diagnostics
                assert "unavailable" not in diagnostics
                launch = json.loads(configured.summary.read_text())["launch"]
                assert launch["launcher"] == f"custom:{launcher}"
                assert len(launch["failures"]) == (name == "launcher-config-fallback")
        finally:
            drop_in.unlink()
        report("configured launchers follow CLI choices and precede implicit mux")
        fallback = Round(
            "launcher-fallback",
            ["review", "plan.md", "--launcher", "custom:/missing/launcher"],
        )
        fallback.finish(True)
        diagnostics = fallback.err.read_text()
        assert "unavailable" not in diagnostics
        assert re.search(
            r"^launcher: tmux-(?:floating|split)$", diagnostics, re.MULTILINE
        )
        launch = json.loads(fallback.summary.read_text())["launch"]
        assert f"launcher: {launch['launcher']}\n" in diagnostics
        assert launch["failures"][0]["launcher"] == "custom:/missing/launcher"
        assert all(failure["reason"] for failure in launch["failures"])
        report("custom launcher check/open/close round trip and unavailable fallback")
    finally:
        tmux("kill-server")


if __name__ == "__main__":
    if len(sys.argv) > 1 and sys.argv[1] == "--child":
        child(sys.argv[2])
    else:
        parser = argparse.ArgumentParser(description=__doc__)
        parser.add_argument(
            "--binary",
            type=Path,
            help="test an existing Critty binary instead of building",
        )
        parser.add_argument(
            "--tmux",
            default=shutil.which("tmux"),
            help="tmux executable (default: PATH)",
        )
        parser.add_argument(
            "--keep", action="store_true", help="retain fixtures and logs after the run"
        )
        args = parser.parse_args()
        if args.tmux is None:
            parser.error("tmux is required")
        # Keep Unix socket paths short, including on macOS where TMPDIR is long.
        root = Path(tempfile.mkdtemp(prefix="critty-e2e-", dir="/tmp"))
        try:
            binary = args.binary.resolve() if args.binary else root / "critty"
            if not args.binary:
                repo = Path(__file__).resolve().parent.parent
                subprocess.run(
                    ["go", "build", "-o", str(binary), "./cmd/critty"],
                    cwd=repo,
                    check=True,
                )
            tmux_binary = Path(args.tmux).resolve()
            configure(root, binary, tmux_binary)
            # Each companion suite owns its own temporary state and tmux server.
            # Run them in separate processes because launcher tests fork a PTY.
            with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
                companion_suites = [
                    pool.submit(
                        subprocess.run,
                        [
                            sys.executable,
                            "-B",
                            str(Path(__file__).with_name(script)),
                            "--binary",
                            str(binary),
                            "--tmux",
                            str(tmux_binary),
                        ],
                        check=True,
                    )
                    for script in ("tmux_launchers.py", "tmux_image_probe.py")
                ]
                scenarios()
                for suite in companion_suites:
                    suite.result()
        finally:
            if args.keep:
                print(f"Fixtures and logs: {root}")
            else:
                shutil.rmtree(root)
