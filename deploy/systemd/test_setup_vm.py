import os
import pty
import re
import select
import shlex
import shutil
import signal
import subprocess
import tempfile
import textwrap
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]

CLOSED_TO_ROOT = 0o000
OPEN = 0o700

AS_ACCOUNT = """/usr/bin/touch "$ROOT/busy-$ACCOUNT.$$"
/bin/chmod 0700 "$ROOT/home/$ACCOUNT"
/bin/mv "$ROOT/etc/tsune" "$ROOT/etc/of-root" 2>/dev/null
/usr/bin/env "$@"
status=$?
/bin/mv "$ROOT/etc/of-root" "$ROOT/etc/tsune" 2>/dev/null
/bin/rm "$ROOT/busy-$ACCOUNT.$$"
/bin/ls "$ROOT/busy-$ACCOUNT".* >/dev/null 2>&1 || /bin/chmod 0000 "$ROOT/home/$ACCOUNT"
exit $status"""

FAKES = {
    "id": 'if [ "${1-}" = -u ]; then echo 0; else [ -d "$ROOT/home/$1" ]; fi',
    "useradd": 'mkdir "$ROOT/home/${@: -1}"',
    "chmod": """case ${@: -1} in
"$ROOT"/home/tsune|"$ROOT"/home/tsune-runner) echo "$*" >>"$ROOT/modes" ;;
*) exec /bin/chmod "$@" ;;
esac""",
    "sysctl": "echo 0",
    "getent": 'echo "$2:x:1:1::$ROOT/home/$2:/bin/bash"',
    "curl": """while [ $# -gt 0 ]; do
  case $1 in
  -o) file=$2; shift ;;
  http*) url=$1 ;;
  esac
  shift
done
echo "$url" >>"$ROOT/fetched"
[ "$url" != "${BROKEN-}" ] || exit 22
[ -z "${file-}" ] || cp "$UNITS/${url##*/}" "$file\"""",
    "apt-get": '[ "${BROKEN-}" != "apt-get $1" ]',
    "git": """[ "$1" = clone ] || exit 1
echo "${ACCOUNT-root}" >"$ROOT/cloned"
mkdir -p "${@: -1}"
echo "github: {handle: ours}" >"${@: -1}/config.yaml\"""",
    "install": 'words=(); while [ $# -gt 0 ]; do case $1 in -o|-g) shift ;; *) words+=("$1") ;; esac; shift; done; exec /usr/bin/install "${words[@]}"',
    "env": """[ "$1" = -i ] || exec /usr/bin/env "$@"
shift
exec /usr/bin/env -i ${ACCOUNT+ACCOUNT="$ACCOUNT"} ROOT="$ROOT" UNITS="$UNITS" BROKEN="${BROKEN-}" "${@/#PATH=/PATH=$ROOT/bin:}\"""",
    "setsid": """[ "$1" = --wait ] || exit 1
shift
exec /usr/bin/perl -MPOSIX -e 'if (getpgrp() == $$ and my $child = fork) { waitpid $child, 0; exit($? >> 8 || $?) }
  POSIX::setsid() > 0 or die "setsid: $!"; exec @ARGV or die "$ARGV[0]: $!"' -- "$@\"""",
    # Each account says what it still has of root at the moment that it starts.
    "runuser": """pty=
while [ "$1" != -- ]; do
  case $1 in
  -u) export ACCOUNT=$2 ;;
  -P) pty='-P ' ;;
  esac
  shift
done
shift
[ -n "$pty" ] || /usr/bin/perl -e '
  my @has = grep { -t $_->[1] } ["stdin", *STDIN], ["stdout", *STDOUT], ["stderr", *STDERR];
  push @has, ["a terminal"] if open my $terminal, "+<", "/dev/tty";
  push @has, ["the environment"] if exists $ENV{OF_ROOT};
  open my $log, ">>", "$ENV{ROOT}/sessions";
  print $log "$ENV{ACCOUNT} has ", (join(", ", map { $_->[0] } @has) || "nothing"), "\\n"'
[ -z "$pty" ] || [ -z "${OF_ROOT-}" ] || pty='-P with the environment of root '
echo "$ACCOUNT $pty$*" >>"$ROOT/runs"
""" + AS_ACCOUNT,
    "su": """login=
[ "$1" != - ] || { login=1; shift; }
export ACCOUNT=$1 HOME=$ROOT/home/$1
[ "$2" = -c ] || exit 1
if [ -n "$login" ]; then
  set -- env -i PATH="$PATH" ROOT="$ROOT" ACCOUNT="$ACCOUNT" HOME="$HOME" /bin/bash -c "cd && $3"
else
  set -- /bin/bash -c "$3"
fi
""" + AS_ACCOUNT,
    "tsune": """echo "${ACCOUNT-root} $*" >>"$ROOT/tsune-calls"
PATH=/usr/bin:/bin
folder=$HOME/.tsune
settings=$folder/runner.yaml
token=
[ ! -e "$settings" ] || token=$(sed -n 's/^token_file: "\\(.*\\)"$/\\1/p' "$settings")
[ ! -e "$ROOT/reads-$ACCOUNT" ] || token=$(cat "$ROOT/reads-$ACCOUNT")
case ${token:=state/runner.token} in
/*) ;;
'~/'*) token=$HOME/${token#'~/'} ;;
*) token=$folder/$token ;;
esac
check_settings() {
  if [ -e "$settings" ] && grep -q '^fault' "$settings"; then
    echo "tsune: parse config $settings: unknown key fault on line 1" >&2
    exit 2
  fi
}
case "$*" in
init*)
  check_settings
  mkdir -p "$folder/state"
  for name in config.yaml runner.yaml; do
    [ -e "$folder/$name" ] || echo made >"$folder/$name"
  done
  if [ ! -e "$token" ]; then
    if [ -e "$ROOT/local-is-revoked" ]; then
      echo 'tsune: the token "local" is revoked, so tsune init cannot replace it. To make a new token, run tsune token create local-2 --runner' >&2
      exit 2
    fi
    mkdir -p "$(dirname "$token")"
    echo made >"$token"
  fi ;;
"runner set-token --check")
  check_settings
  if [ -e "$ROOT/answer" ]; then
    cat "$ROOT/answer"
  elif [ -e "$settings" ] && grep -q '^control_plane: http://10[.]' "$settings"; then
    echo elsewhere
  elif [ -e "$token" ]; then
    echo present
  else
    echo missing
  fi ;;
"runner set-token")
  check_settings
  [ ! -e "$ROOT/write-fails" ] || exit 2
  umask 077
  mkdir -p "$(dirname "$token")"
  cat >"$token" ;;
"runner check --repo owner/name") echo "$ACCOUNT $HOME ${GH_TOKEN-none}" >>"$ROOT/checked" ;;
*) echo "tsune: unknown command: $*" >&2; exit 2 ;;
esac""",
    "systemctl": """echo "$*" >>"$ROOT/calls"
command=$1; shift
for unit in "$@"; do
  unit=${unit%.service}
  case "$command $*" in
  try-restart*) [ ! -e "$ROOT/active-$unit" ] || echo "$unit" >>"$ROOT/started" ;;
  start*|restart*|reload-or-restart*|enable*--now*) echo "$unit" >>"$ROOT/started" ;;
  is-active*) [ -e "$ROOT/active-$unit" ] || exit 3 ;;
  esac
done""",
}

# Each of these programs opens the files that its arguments name.
OPENS = ("awk", "cat", "chown", "cp", "grep", "head", "install", "ln", "mkdir", "mv", "rm", "sed", "stat", "tail", "tee", "test", "touch")
LOGS = """echo "${ACCOUNT-root} ${0##*/} $*" >>"$ROOT/opens"
if [ "${0##*/}" = cat ]; then
  kind=read; [ $# != 0 ] || kind=write
  if [ -e "$ROOT/$kind-fails" ]; then
    PATH=/usr/bin:/bin
    cat "$@" | head -c 5
    echo "cat: the $kind fails" >&2
    exit 1
  fi
fi
"""


def opened_by_root(commands):
    """The paths in the home of an account that root itself opens in these commands."""
    words = shlex.shlex(commands.replace("\\\n", " ").replace("\n", " ; "), posix=True, punctuation_chars=True)
    words.whitespace_split = True
    opened, program, before, target = [], None, None, False
    for word in words:
        if set(word) <= set("();|&"):
            program = None
        elif set(word) <= set("<>"):
            target = True
        elif not target and program is None and (word in ("env", "-i", "setsid", "--wait") or re.match(r"\w+=", word)):
            continue
        else:
            program = program or word
            if program == "bash" and before == "-c":
                opened += opened_by_root(word)
            elif re.search(r"/home/[^/]+/|~", word) and (target or program not in ("runuser", "su")):
                opened.append(word)
            target = False
        before = word
    return opened


class SetupVMTests(unittest.TestCase):
    """The script runs here with a folder in place of the root of the machine."""

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name).resolve()
        for name in ("bin", "etc/systemd/system", "home/tsune", "home/tsune-runner", "opt/tsune-agents/.local/bin", "usr/local/bin"):
            (self.root / name).mkdir(parents=True)
        (self.root / "etc/os-release").write_text("ID=debian\n", encoding="utf-8")
        for name in OPENS:
            self.program(self.root / "bin" / name, LOGS + FAKES.get(name, 'PATH=/usr/bin:/bin; exec "${0##*/}" "$@"'))
        for name, body in FAKES.items():
            if name not in OPENS:
                self.program(self.root / "bin" / name, body)
        for name in ("codex", "claude"):
            self.program(self.root / "opt/tsune-agents/.local/bin" / name, "")
        text = (ROOT / "scripts" / "setup-vm.sh").read_text(encoding="utf-8")
        self.script = self.root / "setup-vm.sh"
        self.script.write_text(self.moved(text), encoding="utf-8")

    def moved(self, text):
        return re.sub(r"(?<![\w/.:>}~])/(?=(?:etc|opt|usr/local|home)/)", f"{self.root}/", text)

    def program(self, path, body):
        path.write_text(f"#!/bin/bash\n{body}\n", encoding="utf-8")
        path.chmod(0o755)

    def environment(self):
        return {"PATH": f"{self.root}/bin:/usr/bin:/bin", "HOME": str(self.root), "ROOT": str(self.root), "UNITS": str(ROOT / "deploy" / "systemd"), "TSUNE_VERSION": "v1.0.0"}

    def set_up(self, fails=False, broken=""):
        for name in ("started", "calls", "opens", "runs", "modes", "fetched", "tsune-calls"):
            (self.root / name).unlink(missing_ok=True)
        self.set_homes(CLOSED_TO_ROOT)
        try:
            result = subprocess.run(
                ["/bin/bash", str(self.script)],
                env={**self.environment(), "BROKEN": broken},
                cwd=self.root,
                capture_output=True,
                text=True,
            )
        finally:
            self.set_homes(OPEN)
        self.said = result.stdout + result.stderr
        if fails is not None:
            self.assertEqual(result.returncode != 0, fails, result.stdout + result.stderr)
        started = self.root / "started"
        return result.stdout, started.read_text(encoding="utf-8").split() if started.exists() else []

    def set_homes(self, mode):
        for home in (self.root / "home").iterdir():
            home.chmod(mode)

    def lines(self, name):
        path = self.root / name
        return path.read_text(encoding="utf-8").replace(str(self.root), "").splitlines() if path.exists() else []

    def files(self):
        return {
            str(path.relative_to(self.root)): path.read_bytes()
            for folder in ("home", "etc")
            for path in sorted((self.root / folder).rglob("*"))
            if path.is_file()
        }

    def assertNoTokenChanged(self):
        calls = [call for call in self.lines("tsune-calls") if not call.endswith(" --check")]
        self.assertEqual(calls, [], "init can end the token of the runner")

    def test_a_new_machine_has_no_account_so_the_control_plane_waits(self):
        output, started = self.set_up()
        for name in ("runner.yaml", "state/runner.token"):
            self.assertEqual(self.read(f"tsune-runner/.tsune/{name}"), "made\n")
            self.assertIsNone(self.read(f"tsune/.tsune/{name}"), "an agent of the control plane's user could read it")
        self.assertEqual(started, [], "without an account the unit ends and starts again every 5 seconds")
        self.assertNotIn("bootstrap complete", output)
        self.assertRegex(output, r"(?i)control plane[^.]*account|account[^.]*control plane")
        self.assertIn("TSUNE_GITHUB_HANDLE", output)
        self.assertRegex(output, r"systemctl (enable --now|start|restart) tsune-control-plane")

    def test_a_second_run_restarts_what_runs(self):
        self.set_up()
        for unit in ("tsune-control-plane", "tsune-runner"):
            (self.root / f"active-{unit}").touch()
        self.assertEqual(sorted(self.set_up()[1]), ["tsune-control-plane", "tsune-runner"])

    def test_a_second_run_starts_nothing_that_a_person_stopped(self):
        self.set_up()
        self.assertEqual(self.set_up()[1], [])

    def start_command(self, unit):
        """The command that systemd runs, with the files that change the unit."""
        folder = self.root / "etc/systemd/system"
        lines = []
        for path in [folder / unit, *sorted((folder / f"{unit}.d").glob("*.conf"))]:
            lines += path.read_text(encoding="utf-8").splitlines()
        return [line for line in lines if line.startswith("ExecStart=/")][-1].replace(str(self.root), "")

    def write(self, files):
        for name, body in files.items():
            path = self.root / "home" / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(body, encoding="utf-8")

    def read(self, name):
        path = self.root / "home" / name
        return path.read_text(encoding="utf-8") if path.exists() else None

    def test_a_new_token_goes_where_the_runner_reads_it(self):
        self.set_up()
        for token_file in ("keys/token", f"{self.root}/home/tsune-runner/keys/token"):
            with self.subTest(token_file=token_file):
                self.write({"tsune-runner/.tsune/runner.yaml": f'token_file: "{token_file}"\n'})
                self.set_up()
                folder = "" if token_file.startswith("/") else ".tsune/"
                self.assertEqual(self.read(f"tsune-runner/{folder}keys/token"), "made\n")

    def test_a_new_token_goes_where_tsune_reads_it_and_not_where_the_text_seems_to_say(self):
        for written in ("token_file: >-\n  keys/token", "token_file: decoy", 'token_file: "decoy"', "# token_file: decoy", "{token_file: decoy}", '"token\\u005ffile": decoy'):
            with self.subTest(written=written):
                self.empty_the_homes()
                self.write({"tsune-runner/.tsune/runner.yaml": f"{written}\n"})
                (self.root / "reads-tsune-runner").write_text("~/of tsune/token", encoding="utf-8")
                self.set_up()
                self.assertEqual(self.read("tsune-runner/of tsune/token"), "made\n", self.said)
                names = sorted(str(path.relative_to(self.root / "home/tsune-runner")) for path in (self.root / "home/tsune-runner").rglob("*") if path.is_file())
                self.assertEqual(names, [".tsune/runner.yaml", "of tsune/token"])
                self.assertIsNone(self.read("tsune/.tsune/state/runner.token"), "an agent of the control plane's user could read it")

    def test_the_token_follows_the_settings_that_a_person_wrote_before_the_first_run(self):
        self.write({"tsune/.tsune/runner.yaml": 'token_file: "~/my keys/token"\n'})
        self.set_up()
        self.assertEqual(self.read("tsune-runner/.tsune/runner.yaml"), 'token_file: "~/my keys/token"\n')
        self.assertEqual(self.read("tsune-runner/my keys/token"), "made\n")
        left = [name for name in self.files() if name.startswith("home/tsune/") and "token" in name or name == "home/tsune/.tsune/runner.yaml"]
        self.assertEqual(left, [], "an agent of the control plane's user could read it")

    def test_settings_that_no_runner_uses_do_not_hide_the_new_token(self):
        self.write({"tsune-runner/.tsune/runner.yaml": "slots: 7\n", "tsune/.tsune/runner.yaml": 'token_file: "keys/token"\n'})
        self.set_up()
        self.assertEqual(self.read("tsune-runner/.tsune/runner.yaml"), "slots: 7\n")
        self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "made\n")
        self.assertIsNone(self.read("tsune/.tsune/keys/token"), "an agent of the control plane's user could read it")

    def test_a_fault_in_the_settings_stops_it_before_the_old_token_ends(self):
        for owner in ("tsune-runner", "tsune"):
            with self.subTest(owner=owner):
                self.empty_the_homes()
                self.write({f"{owner}/.tsune/runner.yaml": "fault: 1\n"})
                for run in ("first", "second"):
                    self.set_up(fails=True)
                    self.assertRegex(self.said, r"home/tsune(-runner)?/\.tsune/runner\.yaml: unknown key fault")
                    self.assertNoTokenChanged()
                    kept = [self.read(f"{account}/.tsune/runner.yaml") for account in ("tsune", "tsune-runner")]
                    self.assertIn("fault: 1\n", kept, f"the {run} run deletes the only copy")

    def test_an_answer_that_the_script_does_not_know_stops_it_before_the_old_token_ends(self):
        for answer in ("", "perhaps\n", "missing token\n"):
            with self.subTest(answer=answer):
                self.empty_the_homes()
                (self.root / "answer").write_text(answer, encoding="utf-8")
                self.set_up(fails=True)
                self.assertNoTokenChanged()

    def test_a_later_run_keeps_the_token_that_the_runner_has(self):
        self.set_up()
        self.write({"tsune-runner/.tsune/state/runner.token": "mch_works\n"})
        for unit in ("tsune-control-plane", "tsune-runner"):
            (self.root / f"active-{unit}").touch()
        before = self.files()
        self.set_up()
        self.assertEqual(self.files(), before)
        self.assertNoTokenChanged()

    def test_a_failed_download_changes_no_token_and_no_unit(self):
        self.set_up()
        needs = ["apt-get update", "apt-get install", *self.lines("fetched")]
        self.assertGreaterEqual(len(needs), 7, needs)
        for broken in needs:
            for waits in (False, True):
                with self.subTest(broken=broken, waits=waits):
                    self.empty_the_homes()
                    self.write({"tsune-runner/.tsune/runner.yaml": 'token_file: "keys/new"\n', "tsune-runner/.tsune/state/runner.token": "mch_old\n"})
                    if waits:
                        self.write({"tsune/.tsune/state/runner.token": "mch_next\n"})
                    (self.root / "etc/systemd/system/tsune-runner.service").write_text("of the last release\n", encoding="utf-8")
                    (self.root / "active-tsune-runner").touch()
                    before = self.files()
                    _, started = self.set_up(fails=True, broken=broken)
                    self.assertEqual(self.files(), before)
                    self.assertNoTokenChanged()
                    self.assertEqual(started, [])

    def test_a_runner_of_another_control_plane_keeps_its_token(self):
        settings = "control_plane: http://10.0.0.5:7331\n"
        for owner in ("tsune-runner", "tsune"):
            for token in ("mch_theirs\n", None):
                with self.subTest(owner=owner, token=token):
                    self.empty_the_homes()
                    self.write({f"{owner}/.tsune/runner.yaml": settings, "tsune/.tsune/state/runner.token": "mch_of_this_machine\n"})
                    if token:
                        self.write({"tsune-runner/.tsune/state/runner.token": token})
                    for run in ("first", "second"):
                        self.set_up()
                        self.assertNoTokenChanged()
                        self.assertEqual(self.read("tsune-runner/.tsune/runner.yaml"), settings)
                        self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), token)
                        said = [line for line in self.said.splitlines() if "another machine" in line and "token" in line]
                        self.assertEqual(len(said), 1, f"the {run} run says nothing about the token:\n{self.said}")

    def test_a_revoked_token_named_local_stops_no_run_while_the_runner_has_a_token(self):
        self.set_up()
        (self.root / "local-is-revoked").touch()
        self.write({"tsune-runner/.tsune/state/runner.token": "mch_local-2\n"})
        for _ in range(2):
            self.set_up()
            self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "mch_local-2\n")

    def test_the_advice_of_init_about_a_revoked_token_helps_for_each_later_run(self):
        self.set_up()
        (self.root / "local-is-revoked").touch()
        (self.root / "home/tsune-runner/.tsune/state/runner.token").unlink()
        self.set_up(fails=True)
        self.assertIn("tsune token create local-2 --runner", self.said)
        self.write({"tsune/.tsune/state/runner.token": "mch_local-2\n"})
        for _ in range(3):
            self.set_up()
            self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "mch_local-2\n")
            self.assertIsNone(self.read("tsune/.tsune/state/runner.token"))

    def opened_by(self, program):
        """The account and the arguments of each call of the program."""
        lines = (self.root / "opens").read_text(encoding="utf-8").replace(str(self.root), "").splitlines()
        calls = [line.split(" ", 2) for line in lines]
        return [(account, arguments) for account, name, arguments in calls if name == program]

    def test_each_account_reads_and_deletes_only_its_own(self):
        for run in ("first", "second"):
            with self.subTest(run=run):
                (self.root / "home/tsune-runner/.tsune/state/runner.token").unlink(missing_ok=True)
                self.set_up()
                for program in ("cat", "rm", "mv", "sed"):
                    homes = [(account, home) for account, arguments in self.opened_by(program) for home in re.findall(r"/home/([^/]+)/", arguments)]
                    if program in ("cat", "rm"):
                        self.assertIn(("tsune", "tsune"), homes)
                    self.assertEqual([call for call in homes if call[0] != call[1]], [], f"{program} runs as the wrong account")
                self.assertIn(("tsune-runner", "-e /home/tsune-runner/.tsune/runner.yaml"), self.opened_by("test"), "root follows a link of the account")

    def test_only_the_runner_can_read_what_moves_and_nobody_sees_the_token(self):
        self.write({"tsune/.tsune/state/runner.token": "mch_secret\n"})
        self.set_up()
        home = self.root / "home/tsune-runner/.tsune"
        self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "mch_secret\n")
        for path, mode in ((home, 0o700), (home / "state", 0o700), (home / "runner.yaml", 0o600), (home / "state/runner.token", 0o600)):
            self.assertEqual(oct(path.stat().st_mode & 0o777), oct(mode), path)
        self.assertEqual(sorted(path.name for path in home.rglob("*")), ["runner.token", "runner.yaml", "state"], "a part of a copy stays")
        self.assertNotIn("mch_secret", self.said + "".join((self.root / name).read_text(encoding="utf-8") for name in ("opens", "runs", "tsune-calls")), "the list of processes shows it to each user")

    def test_a_new_machine_needs_no_config_in_its_units(self):
        self.set_up()
        self.assertEqual(self.start_command("tsune-control-plane.service"), "ExecStart=/usr/local/bin/tsune start --no-runner")
        self.assertEqual(self.start_command("tsune-runner.service"), "ExecStart=/usr/local/bin/tsune runner start")

    def test_a_copy_that_stops_loses_nothing_and_leaves_no_half_file(self):
        for kind in ("read", "write"):
            with self.subTest(stops=kind):
                self.empty_the_homes()
                self.write({"tsune/.tsune/runner.yaml": "slots: 7\n"})
                self.stop_when(kind)
                for run in ("first", "second"):
                    self.set_up(fails=True)
                    self.assertIsNone(self.read("tsune-runner/.tsune/runner.yaml"), "a runner with a part of its settings can lack its credentials or its sandbox.deny")
                    self.assertEqual(self.read("tsune/.tsune/runner.yaml"), "slots: 7\n", f"the {run} run deletes the only copy")
                self.go_on(kind)
                self.set_up()
                self.assertEqual(self.read("tsune-runner/.tsune/runner.yaml"), "slots: 7\n")
                self.assertIsNone(self.read("tsune/.tsune/runner.yaml"))

                self.write({"tsune/.tsune/state/runner.token": "mch_next\n"})
                self.stop_when(kind)
                self.set_up(fails=True)
                self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "made\n", "the runner has half a token")
                self.assertEqual(self.read("tsune/.tsune/state/runner.token"), "mch_next\n")
                self.go_on(kind)
                self.set_up()
                self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "mch_next\n")

    def empty_the_homes(self):
        for account in ("tsune", "tsune-runner"):
            shutil.rmtree(self.root / "home" / account)
            (self.root / "home" / account).mkdir()

    def stop_when(self, kind):
        (self.root / f"{kind}-fails").touch()

    def go_on(self, kind):
        (self.root / f"{kind}-fails").unlink()

    def test_a_second_run_keeps_the_settings_of_the_runner(self):
        self.set_up()
        self.write({"tsune-runner/.tsune/runner.yaml": "slots: 7\n"})
        self.set_up()
        self.assertEqual(self.read("tsune-runner/.tsune/runner.yaml"), "slots: 7\n")
        self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "made\n")
        for name in ("runner.yaml", "state/runner.token"):
            self.assertIsNone(self.read(f"tsune/.tsune/{name}"), "an agent of the control plane's user could read it")

    def test_root_opens_no_file_in_the_home_of_an_account(self):
        for run in ("first", "second"):
            with self.subTest(run=run):
                self.set_up()
                opens = (self.root / "opens").read_text(encoding="utf-8").replace(str(self.root), "").splitlines()
                self.assertTrue([line for line in opens if line.startswith("tsune ")], "the test sees no program of an account")
                self.assertEqual([line for line in opens if re.search(r"^root .*/home/tsune(-runner)?/", line)], [], "an account can put a link there, and root follows it")

    def test_root_cannot_open_a_home_with_a_redirect(self):
        text = self.script.read_text(encoding="utf-8")
        self.set_up()
        home = f"{self.root}/home/tsune-runner/.tsune"
        for line, fails in ((f'echo x >"{home}/x"', True), (f'read -r _ <"{home}/runner.yaml"', True), (f'[[ -e {home}/runner.yaml ]]', True), (f'echo x >"{self.root}/etc/tsune/x"', False)):
            with self.subTest(line=line):
                self.script.write_text(f"{text}\n{line}\n", encoding="utf-8")
                self.set_up(fails=fails)

    def test_no_other_user_can_open_the_homes(self):
        for run in ("first", "second"):
            with self.subTest(run=run):
                self.set_up()
                self.assertEqual(sorted(self.lines("modes")), ["0700 /home/tsune", "0700 /home/tsune-runner"])

    def test_root_deletes_nothing_through_a_link_of_an_account(self):
        victim = self.root / "etc/other"
        for name in ("runner.yaml", "state/runner.token"):
            (victim / name).parent.mkdir(parents=True, exist_ok=True)
            (victim / name).write_text("of root", encoding="utf-8")
        self.write({"tsune-runner/.tsune/runner.yaml": "slots: 7\n"})
        (self.root / "home/tsune/.tsune").symlink_to(victim)
        # One user runs all accounts here, so this rm refuses an account what only root can delete.
        rm = self.root / "bin/rm"
        rm.write_text(rm.read_text(encoding="utf-8").replace("PATH=/usr/bin:/bin; exec", '[ -z "${ACCOUNT-}" ] || exit 1\nPATH=/usr/bin:/bin; exec'), encoding="utf-8")

        self.set_up(fails=None)

        for name in ("runner.yaml", "state/runner.token"):
            self.assertTrue((victim / name).exists(), f"root deletes {name} in a folder that a link of the account names")

    def run_as_root(self, command):
        result = subprocess.run(["/bin/bash", "-euc", self.moved(command)], env=self.environment(), cwd=self.root, capture_output=True, text=True)
        self.set_homes(OPEN)
        self.assertEqual(result.returncode, 0, f"{command}\n{result.stdout}{result.stderr}")
        return result.stdout + result.stderr

    def section(self, heading):
        page = (ROOT / "docs/vm-deployment.md").read_text(encoding="utf-8")
        return re.search(rf"(?ms)^## {re.escape(heading)}\n(.*?)(?=^## |\Z)", page).group(1)

    def blocks(self, text):
        return [textwrap.dedent(block) for block in re.findall(r"(?ms)^ *```sh\n(.*?)^ *```", text)]

    def test_the_steps_that_check_the_runner_work_as_they_are_written(self):
        printed, _ = self.set_up()
        steps = self.section("Configure Tsune")
        secrets = self.root / "etc/tsune/runner.env"
        secrets.write_text("GH_TOKEN=ghp_fixture\n", encoding="utf-8")
        for name, text in (("printed", printed.replace(str(self.root), "")), ("docs", steps)):
            with self.subTest(text=name):
                (self.root / "checked").unlink(missing_ok=True)
                commands = [command for command in [*re.findall(r"(?<!`)`([^`]+)`(?!`)", text), *self.blocks(text)] if "tsune runner check" in command]
                self.assertEqual(len(commands), 1, commands)
                said = self.run_as_root(commands[0])
                self.assertEqual(self.lines("checked"), ["tsune-runner /home/tsune-runner ghp_fixture"])
                self.assertNotIn("ghp_fixture", said + commands[0])
                self.assertEqual(oct(secrets.stat().st_mode & 0o777), oct(0o600))
                self.assertEqual(oct(secrets.parent.stat().st_mode & 0o777), oct(0o700))

    def test_root_opens_no_file_in_the_home_of_an_account_on_the_page(self):
        for line, opened in (
            ("rm -f /home/tsune/.tsune/runner.yaml", 1),
            ("cd / && install -m 0600 /home/tsune/a \\\n  /home/tsune-runner/a", 2),
            ("runuser -u tsune -- cat /home/tsune/a >/home/tsune-runner/a", 1),
            ("su - tsune -c 'cat a' | tee /home/tsune-runner/a", 1),
            ("(umask 077; cat </home/tsune/a)", 1),
            ("rm ~tsune/a", 1),
            ("runuser -u tsune -- cat /home/tsune/a | su - tsune-runner -c 'cat > ~/a'", 0),
            ("chmod 0700 /home/tsune", 0),
            ("env -i HOME=/home/tsune cat /home/tsune/a", 1),
            ("env -i bash -c 'runuser -u tsune -- cat /home/tsune/a | tee /home/tsune-runner/a'", 1),
            ("env -i bash -o pipefail -c 'runuser -u tsune -- cat /home/tsune/a &&\n rm /home/tsune/a'", 1),
            ("env -i bash -c 'setsid --wait runuser -u tsune -- cat /home/tsune/a' </dev/null 2>&1 | cat", 0),
            ("setsid --wait cat /home/tsune/a", 1),
        ):
            self.assertEqual(len(opened_by_root(line)), opened, line)
        page = (ROOT / "docs/vm-deployment.md").read_text(encoding="utf-8")
        blocks = self.blocks(page)
        self.assertTrue([block for block in blocks if "/home/tsune" in block])
        for block in blocks:
            self.assertEqual(opened_by_root(block), [], block)

    def test_the_page_gives_the_runner_a_new_token_in_place_of_a_lost_or_dead_one(self):
        self.makes_tokens()
        for old in (None, "mch_dead\n"):
            with self.subTest(old=old):
                self.empty_the_homes()
                self.write({"tsune-runner/.tsune/runner.yaml": 'token_file: "keys/token"\n', "tsune/.tsune/state/runner.token": "mch_waits\n"})
                if old:
                    self.write({"tsune-runner/.tsune/keys/token": old})
                (self.root / "started").unlink(missing_ok=True)
                self.set_homes(CLOSED_TO_ROOT)
                said = "".join(self.run_as_root(block) for block in self.blocks(self.section("Replace a lost runner token")))
                self.assertEqual(self.read("tsune-runner/.tsune/keys/token"), "mch_next\n")
                self.assertIsNone(self.read("tsune/.tsune/state/runner.token"))
                self.assertEqual(self.lines("made-by"), ["tsune"])
                self.assertNotIn("mch_next", said)
                self.assertEqual(self.lines("started"), ["tsune-runner"])

    def run_in_a_terminal(self, *command):
        """Each stream of the command is the terminal of root, and the environment holds a value of root."""
        for name in ("sessions", "runs"):
            (self.root / name).unlink(missing_ok=True)
        self.set_homes(CLOSED_TO_ROOT)
        process, terminal = pty.fork()
        if process == 0:
            os.chdir(self.root)
            os.execve(command[0], command, {**self.environment(), "OF_ROOT": "1"})
        said = b""
        try:
            while part := os.read(terminal, 4096):
                said += part
        except OSError:  # Linux gives an error at the end
            pass
        os.close(terminal)
        code = os.waitstatus_to_exitcode(os.waitpid(process, 0)[1])
        self.set_homes(OPEN)
        return code, said.decode()

    def test_the_test_sees_what_a_program_has_of_root(self):
        self.run_in_a_terminal("/bin/bash", "-c", "runuser -u tsune -- setsid --wait true; setsid --wait runuser -u tsune -- true")
        self.assertEqual(self.lines("sessions"), ["tsune has stdin, stdout, stderr, a terminal, the environment", "tsune has stdin, stdout, stderr, the environment"])

    def assertNothingOfRoot(self, said):
        self.assertTrue(self.lines("runs"), said)
        with_a_terminal_of_its_own = [run for run in self.lines("runs") if re.match(r"\S+ -P ", run)]
        self.assertEqual([run for run in with_a_terminal_of_its_own if " -P with the environment " in run], [])
        self.assertEqual(len(self.lines("sessions")) + len(with_a_terminal_of_its_own), len(self.lines("runs")))
        self.assertLessEqual(set(self.lines("sessions")), {"tsune has nothing", "tsune-runner has nothing"}, said)

    def test_a_program_of_another_account_gets_no_terminal_of_root(self):
        for run in ("first", "second", "with a token that waits"):
            with self.subTest(run=run):
                if run == "with a token that waits":
                    self.write({"tsune/.tsune/state/runner.token": "mch_next\n"})
                code, said = self.run_in_a_terminal("/bin/bash", str(self.script))
                self.assertEqual(code, 0, said)
                self.assertNothingOfRoot(said)
        self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "mch_next\n")
        self.assertIn("Next steps", said)

    def test_a_program_of_another_account_gets_no_terminal_of_root_from_the_page(self):
        printed, _ = self.set_up()
        self.makes_tokens()
        page = (ROOT / "docs/vm-deployment.md").read_text(encoding="utf-8")
        for name, text in (("page", page), ("printed", printed)):
            shells = re.findall(r"(?m)(?:^ *|[`|;&] *)(su [^`\n]*)", text)
            self.assertTrue(shells)
            self.assertEqual([shell for shell in shells if not shell.startswith("su -P - ")], [], name)
        for name, text in (("page", page), ("script", (ROOT / "scripts/setup-vm.sh").read_text(encoding="utf-8"))):
            for start in re.findall(r"(?:\S+ \S+ )?runuser -.*", text):
                self.assertRegex(start, r"runuser -P -u \S+ -- |^setsid --wait runuser -u \S+ -- ", name)
        check = re.search(r"`(env -i [^`]*tsune runner check[^`]*)`", printed).group(1)
        blocks = [block for block in self.blocks(page) if "runuser" in block and "go build" not in block]
        self.assertEqual(len(blocks), 3)
        build = [block for block in self.blocks(page) if "runuser" in block and "go build" in block]
        self.assertEqual(len(build), 1)
        blocks.append(build[0][build[0].index("env -i PATH"):build[0].index("install -d -m 0700")])
        for block in [check, *blocks]:
            with self.subTest(block=block):
                self.empty_the_homes()
                if "token create" in block:
                    self.write({"tsune-runner/.tsune/runner.yaml": "made\n"})
                code, said = self.run_in_a_terminal("/bin/bash", "-euc", self.moved(block).replace("useradd", "true"))
                self.assertEqual(code, 0, said)
                self.assertNothingOfRoot(said)
                self.assertNotRegex(said, "mch_|made")
                for run in self.lines("runs"):
                    self.assertNotIn("mch_", run)

    def test_ctrl_c_stops_the_script(self):
        makes = f"case $* in init*) touch \"$ROOT/init-runs\"; sleep 1; touch \"$ROOT/init-ends\" ;; esac\n{FAKES['tsune']}"
        self.program(self.root / "bin/tsune", makes)
        self.set_homes(CLOSED_TO_ROOT)
        process, terminal = pty.fork()
        if process == 0:
            os.chdir(self.root)
            signal.signal(signal.SIGINT, signal.SIG_DFL)
            os.execve("/bin/bash", ["/bin/bash", str(self.script)], self.environment())
        sent = False
        try:
            while True:
                if not sent and (self.root / "init-runs").exists():
                    os.write(terminal, b"\x03")
                    sent = True
                if select.select([terminal], [], [], 0.05)[0] and not os.read(terminal, 4096):
                    break
        except OSError:
            pass
        os.close(terminal)
        code = os.waitstatus_to_exitcode(os.waitpid(process, 0)[1])
        self.assertTrue(sent)
        self.assertEqual(code, 130)
        self.assertTrue((self.root / "init-ends").exists(), "the program of the account goes on after the script")
        self.set_homes(OPEN)
        self.assertIsNone(self.read("tsune-runner/.tsune/state/runner.token"))
        self.assertFalse((self.root / "calls").exists(), "the script goes on after Ctrl+C")

    def test_a_token_that_waits_does_not_replace_the_one_of_the_page(self):
        self.set_up()
        (self.root / "home/tsune-runner/.tsune/state/runner.token").unlink()
        self.stop_when("write")
        self.set_up(fails=True)
        self.go_on("write")
        self.assertEqual(self.read("tsune/.tsune/state/runner.token"), "made\n")
        self.makes_tokens()
        for block in self.blocks(self.section("Replace a lost runner token")):
            self.run_as_root(block)
        for _ in range(2):
            self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "mch_next\n")
            self.assertIsNone(self.read("tsune/.tsune/state/runner.token"))
            self.set_up()

    def test_an_init_that_fails_stops_the_script_and_names_the_page(self):
        (self.root / "local-is-revoked").touch()
        _, started = self.set_up(fails=True)
        self.assertEqual(started, [])
        self.assertRegex(self.said.splitlines()[-1], r"vm-deployment\.md#replace-a-lost-runner-token.*again")
        self.assertIn("## Replace a lost runner token\n", (ROOT / "docs/vm-deployment.md").read_text(encoding="utf-8"))

    def test_a_step_of_the_page_that_fails_leaves_the_token_that_waits(self):
        self.set_up()
        self.write({"tsune/.tsune/state/runner.token": "mch_waits\n"})
        self.makes_tokens()
        self.stop_when("write")
        block = next(block for block in self.blocks(self.section("Replace a lost runner token")) if "set-token" in block)
        self.run_in_a_terminal("/bin/bash", "-c", self.moved(block))
        self.assertIn("tsune-runner", " ".join(self.lines("runs")))
        self.assertEqual(self.read("tsune/.tsune/state/runner.token"), "mch_waits\n")
        self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "made\n")

    def test_an_empty_file_that_waits_does_not_replace_the_token(self):
        self.set_up()
        self.write({"tsune/.tsune/state/runner.token": ""})
        self.set_up()
        self.assertNoTokenChanged()
        self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "made\n")

    def test_a_runner_with_a_token_and_no_settings_stops_the_script(self):
        self.write({"tsune-runner/.tsune/state/runner.token": "mch_works\n"})
        (self.root / "active-tsune-runner").touch()
        before = self.files()
        _, started = self.set_up(fails=True)
        self.assertEqual(self.files(), before)
        self.assertNoTokenChanged()
        self.assertEqual(started, [])
        self.assertRegex(self.said, r"runner\.yaml.*credentials.*sandbox\.deny.*again")

    def test_the_script_stops_if_the_settings_do_not_reach_the_runner(self):
        fails = """[ -e "$ROOT/home/tsune/.tsune/state/runner.token" ] && [ "$ACCOUNT" = tsune ] && exit 1
"""
        self.program(self.root / "bin/test", LOGS + fails + 'PATH=/usr/bin:/bin; exec test "$@"')
        (self.root / "active-tsune-runner").touch()
        _, started = self.set_up(fails=True)
        self.assertEqual(self.read("tsune/.tsune/runner.yaml"), "made\n")
        self.assertEqual(self.read("tsune/.tsune/state/runner.token"), "made\n")
        self.assertIsNone(self.read("tsune-runner/.tsune/state/runner.token"), "the runner would start without the settings of the person")
        self.assertEqual(started, [])
        self.program(self.root / "bin/test", LOGS + 'PATH=/usr/bin:/bin; exec test "$@"')
        self.set_up()
        for name in ("runner.yaml", "state/runner.token"):
            self.assertEqual(self.read(f"tsune-runner/.tsune/{name}"), "made\n")

    def test_an_error_of_the_system_never_replaces_the_settings_of_the_runner(self):
        fails = """if [ "$2" = tsune-runner ]; then
  echo call >>"$ROOT/runner-calls"
  [ $(/usr/bin/grep -c . "$ROOT/runner-calls") != "$(/bin/cat "$ROOT/call-that-fails")" ] || exit 1
fi
"""
        self.program(self.root / "bin/runuser", fails + FAKES["runuser"])
        for call in (1, 2, 3):
            with self.subTest(call=call):
                self.empty_the_homes()
                self.write({"tsune/.tsune/runner.yaml": "made\n", "tsune-runner/.tsune/runner.yaml": "slots: 7\n", "tsune-runner/.tsune/runner.yaml.new": "slo"})
                for fault in (call, 0):
                    (self.root / "runner-calls").unlink(missing_ok=True)
                    (self.root / "call-that-fails").write_text(str(fault), encoding="utf-8")
                    self.set_up(fails=fault != 0)
                    self.assertEqual(self.read("tsune-runner/.tsune/runner.yaml"), "slots: 7\n")
                self.assertIsNone(self.read("tsune-runner/.tsune/runner.yaml.new"))
                self.assertIsNone(self.read("tsune/.tsune/runner.yaml"))

    def test_the_page_gives_no_token_to_a_runner_without_settings(self):
        self.makes_tokens()
        block = next(block for block in self.blocks(self.section("Replace a lost runner token")) if "set-token" in block)
        _, said = self.run_in_a_terminal("/bin/bash", "-c", self.moved(block))
        self.assertEqual(said, "")
        self.assertIsNone(self.read("tsune-runner/.tsune/state/runner.token"))
        self.assertFalse((self.root / "made-by").exists(), "the token has no use")
        steps = " ".join(self.section("Replace a lost runner token").split())
        self.assertRegex(steps, r"If this prints nothing, the runner has no `runner\.yaml`[^.]*\. Run the setup script again, and then this step\.")
        self.assertRegex(steps, r"If the setup script stopped, or the runner has no `runner\.yaml`, do not restart the runner here\. Run the script again in place of this step\.")

    def test_the_page_helps_a_runner_that_lost_its_home_and_its_token(self):
        self.set_up()
        shutil.rmtree(self.root / "home/tsune-runner/.tsune")
        (self.root / "local-is-revoked").touch()
        self.makes_tokens()
        self.set_up(fails=True)
        self.assertEqual(self.read("tsune-runner/.tsune/runner.yaml"), "made\n")
        self.assertIsNone(self.read("tsune-runner/.tsune/state/runner.token"))
        self.run_as_root(next(block for block in self.blocks(self.section("Replace a lost runner token")) if "set-token" in block))
        self.set_up()
        self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "mch_next\n")

    def test_the_page_runs_only_a_whole_script(self):
        block = next(block for block in self.blocks(self.section("Install with the script")) if "setup-vm.sh" in block)
        (self.root / "setup-vm.sh").write_text('echo old >>"$ROOT/ran"\n', encoding="utf-8")
        for code, ran in ((22, []), (18, []), (0, ["new"])):
            with self.subTest(code=code):
                self.program(self.root / "bin/curl", f"""[ {code} = 22 ] || echo 'echo new >>"$ROOT/ran"' >setup-vm.sh
exit {code}""")
                subprocess.run(["/bin/bash", "-c", block], env=self.environment(), cwd=self.root, capture_output=True, check=code == 0)
                self.assertEqual(self.lines("ran"), ran)

    def test_a_build_from_source_installs_the_agent_as_the_script_does(self):
        script = (ROOT / "scripts/setup-vm.sh").read_text(encoding="utf-8")
        commands = [line.replace('"$agent_home"', "/opt/tsune-agents") for line in script.splitlines() if re.match(r"install -d .*agent_home|env .*claude", line)]
        self.assertEqual(len(commands), 2)
        build = [line.strip() for line in self.section("Build from source instead").splitlines()]
        self.assertEqual([line for line in build if "claude" in line or "tsune-agents" in line], commands)

    def makes_tokens(self):
        makes = 'case "$*" in "token create "*" --runner") echo "$ACCOUNT" >"$ROOT/made-by"; echo mch_next; exit ;; esac'
        self.program(self.root / "bin/tsune", f"{makes}\n{FAKES['tsune']}")

    def test_the_page_makes_the_account_before_the_checkout_in_its_home(self):
        for account in ("tsune", "tsune-runner"):
            (self.root / "home" / account).rmdir()
        commands = [block for block in self.blocks(self.section("Install with the script")) if "setup-vm.sh" not in block]
        self.assertTrue(commands, "the page has no commands for the checkout")
        for command in commands:
            self.run_as_root(command)
        self.assertEqual(self.lines("cloned"), ["tsune"], "root owns the checkout, so the control plane cannot write to it")
        self.assertEqual(self.read("tsune/.tsune/config.yaml"), "github: {handle: ours}\n")
        self.set_up()
        self.assertEqual(self.read("tsune/.tsune/config.yaml"), "github: {handle: ours}\n")
        self.assertEqual(self.read("tsune-runner/.tsune/state/runner.token"), "made\n")


if __name__ == "__main__":
    unittest.main()
