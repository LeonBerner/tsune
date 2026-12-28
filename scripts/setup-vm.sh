#!/usr/bin/env bash

set -euo pipefail

if [[ $(id -u) -ne 0 ]]; then
  echo "run this script as root" >&2
  exit 1
fi

tsune_version=${TSUNE_VERSION:-}
if [[ ! $tsune_version =~ ^v[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?$ ]]; then
  echo "set TSUNE_VERSION to the release being installed, such as v0.5.0" >&2
  exit 2
fi

if [[ ! -r /etc/os-release ]]; then
  echo "unsupported Linux distribution: /etc/os-release is missing" >&2
  exit 1
fi
. /etc/os-release
if [[ ${ID:-} != ubuntu && ${ID:-} != debian ]]; then
  echo "unsupported Linux distribution: ${ID:-unknown}" >&2
  exit 1
fi

export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y bubblewrap ca-certificates curl git gh jq openssh-client tar

# The runner sandboxes each step with bwrap, which needs unprivileged user
# namespaces. Ubuntu 23.10 and later allow them only to a program whose
# AppArmor profile permits them, and ship none for bwrap.
if [[ $(sysctl -n kernel.apparmor_restrict_unprivileged_userns 2>/dev/null || echo 0) == 1 && ! -e /etc/apparmor.d/bwrap ]]; then
  apt-get install -y apparmor
  cat >/etc/apparmor.d/bwrap <<'PROFILE'
abi <abi/4.0>,
include <tunables/global>

profile bwrap /usr/bin/bwrap flags=(unconfined) {
  userns,
  include if exists <local/bwrap>
}
PROFILE
  apparmor_parser -r /etc/apparmor.d/bwrap
fi

# The control plane and the runner run as separate users, so an agent the
# runner starts cannot read the control plane's database, environment or keys.
runtime_user=tsune
runner_user=tsune-runner
home_of() {
  local home
  home=$(getent passwd "$1" | cut -d: -f6)
  if [[ -z $home || ! -d $home ]]; then
    echo "could not determine home directory for $1" >&2
    exit 1
  fi
  printf '%s\n' "$home"
}
for user in "$runtime_user" "$runner_user"; do
  if ! id "$user" >/dev/null 2>&1; then
    useradd --create-home --shell /bin/bash "$user"
  fi
  chmod 0700 "$(home_of "$user")"
done
runtime_home=$(home_of "$runtime_user")
runner_home=$(home_of "$runner_user")

# root installs the agents under agent_home, where every step can run them but
# not change them. So no job can replace what a later one starts.
agent_home=/opt/tsune-agents
install -d -m 0755 "$agent_home"
env HOME="$agent_home" bash -o pipefail -c 'umask 022 && curl -fsSL https://chatgpt.com/codex/install.sh | sh'
env -u SUDO_USER HOME="$agent_home" bash -o pipefail -c 'umask 022 && curl -fsSL https://claude.ai/install.sh | bash'
for agent_command in codex claude; do
  agent_path="$agent_home/.local/bin/$agent_command"
  if [[ ! -x "$agent_path" ]]; then
    echo "$agent_command installer did not create $agent_path" >&2
    exit 1
  fi
done
curl -fsSL "https://raw.githubusercontent.com/LeonBerner/tsune/$tsune_version/install.sh" | \
  env TSUNE_VERSION="$tsune_version" sh

service_base_url="https://raw.githubusercontent.com/LeonBerner/tsune/$tsune_version/deploy/systemd"
service_tmp_dir=$(mktemp -d)
trap 'rm -rf "$service_tmp_dir"' EXIT
curl -fsSL "$service_base_url/tsune-control-plane.service" \
  -o "$service_tmp_dir/tsune-control-plane.service"
curl -fsSL "$service_base_url/tsune-runner.service" \
  -o "$service_tmp_dir/tsune-runner.service"

# Put each download above this line, so that a failed one changes nothing about a token.

# Ctrl+C does not reach the program of another account, so the script stops when that program ends.
trap 'exit 130' INT

# A program of another account gets no terminal of root, so its streams are pipes and its session is its own.
as_account() (
  account=$1
  home=$(home_of "$account") || exit 1
  shift
  [[ ! -t 0 ]] || exec </dev/null
  {
    env -i PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin HOME="$home" \
      setsid --wait runuser -u "$account" -- "$@" 2>&1 >&3 3>&- | tee >&2
  } 3>&1 | tee
)

# Root opens no file in the home of an account. Each account reads and writes its own.
made_config=$runtime_home/.tsune/runner.yaml
made_token=$runtime_home/.tsune/state/runner.token
runner_config=$runner_home/.tsune/runner.yaml

# The runner keeps a runner.yaml that it has. The new name comes only after a whole copy, and the source goes last.
move_settings() {
  if ! as_account "$runtime_user" test -e "$made_config"; then
    return
  fi
  as_account "$runtime_user" cat "$made_config" |
    as_account "$runner_user" sh -c 'umask 077 && mkdir -p "$(dirname "$1")" && cat >"$1.new"' sh "$runner_config"
  as_account "$runner_user" sh -c 'if [ -e "$1" ]; then rm -f "$1.new"; else mv -f "$1.new" "$1"; fi' sh "$runner_config"
  as_account "$runtime_user" rm -f "$made_config"
}

move_settings
found=$(as_account "$runner_user" tsune runner set-token --check)
case $found in
present) ;;
missing)
  if ! as_account "$runtime_user" bash -c 'cd && tsune init'; then
    move_settings
    echo "tsune init failed. If the token is revoked, do not run the command above. Follow https://github.com/LeonBerner/tsune/blob/main/docs/vm-deployment.md#replace-a-lost-runner-token, and run this script again." >&2
    exit 1
  fi
  move_settings
  ;;
elsewhere)
  echo "control_plane in $runner_config is not a loopback address. So this script takes it for another machine, leaves the token of the runner as it is and does not run tsune init."
  ;;
*)
  echo "tsune runner set-token --check gave an answer that this script does not know" >&2
  exit 1
  ;;
esac

if ! as_account "$runner_user" test -e "$runner_config"; then
  echo "$runner_user has no $runner_config, so the runner would start without your credentials and your sandbox.deny. Run this script again. If it stops here again, run su -P - $runner_user, write your settings to ~/.tsune/runner.yaml, such as credentials and sandbox.deny, and run exit. Then run this script again." >&2
  exit 1
fi

# A token that waits here comes from init, or from a person who followed its advice about a revoked token.
if [[ $found == missing ]] || { [[ $found == present ]] && as_account "$runtime_user" test -s "$made_token"; }; then
  # A pipe from one account to the other could save the first part of a token.
  waiting_token=$(as_account "$runtime_user" cat "$made_token")
  printf '%s\n' "$waiting_token" | as_account "$runner_user" tsune runner set-token
  as_account "$runtime_user" rm -f "$made_token"
fi

install -m 0644 "$service_tmp_dir/tsune-control-plane.service" \
  /etc/systemd/system/tsune-control-plane.service
install -m 0644 "$service_tmp_dir/tsune-runner.service" \
  /etc/systemd/system/tsune-runner.service
# The runner's unit needs runner.env to exist, even when it holds nothing, as
# with a GitHub App and a Claude login.
install -d -m 0700 /etc/tsune
for env_file in /etc/tsune/control-plane.env /etc/tsune/runner.env; do
  [[ -e $env_file ]] || install -m 0600 /dev/null "$env_file"
done
systemctl daemon-reload
# Without an account the control plane ends at once, and systemd would start it for ever.
systemctl try-restart tsune-control-plane.service
systemctl try-restart tsune-runner.service

cat <<'EOF'

Tsune is installed. On a new VM, the control plane does not run yet, because
it needs the GitHub account that Tsune works as.

Next steps:
  1. Run `su -P - tsune`, then edit ~/.tsune/config.yaml and set github.handle
     and github.repositories. TSUNE_GITHUB_HANDLE in
     /etc/tsune/control-plane.env can name the account too. Set up a GitHub App
     and add github.app, as in
     https://github.com/LeonBerner/tsune/blob/main/docs/github-app.md.
  2. Run `su -P - tsune-runner`, then edit ~/.tsune/runner.yaml and name in
     credentials the variable each harness reads. Each step runs in a sandbox with a private
     home, where a Claude login saved in ~/.claude does not reach. Use
     ANTHROPIC_API_KEY, or run `/opt/tsune-agents/.local/bin/claude setup-token`
     and use CLAUDE_CODE_OAUTH_TOKEN.
  3. Exit back to root. Put the variables named in runner.yaml's credentials
     and env in /etc/tsune/runner.env. Without a GitHub App, also put GH_TOKEN, for the
     bot account, in both /etc/tsune/runner.env and
     /etc/tsune/control-plane.env. Make both files readable only by root.
  4. Run `systemctl enable --now tsune-control-plane`. If it ran before, run
     `systemctl restart tsune-control-plane` instead.
  5. Without a GitHub App, run this command as root:
     `env -i PATH="$PATH" bash -c 'set -a; . /etc/tsune/runner.env; HOME=/home/tsune-runner; cd / && exec runuser -P -u tsune-runner -- tsune runner check --repo owner/name'`
  6. Run `systemctl enable --now tsune-runner`. If it ran before, run
     `systemctl restart tsune-runner` instead.
  7. Check `systemctl status tsune-control-plane tsune-runner`.
  8. Run `su -P - tsune -c 'tsune token create your-name'` and copy the token.

Keep the control plane on 127.0.0.1. Reach it from your computer with:
  ssh -N -L 7331:127.0.0.1:7331 tsune
then open http://127.0.0.1:7331, sign in with the token and start a job.
EOF
