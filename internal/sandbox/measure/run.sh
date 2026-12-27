#!/bin/bash
# Runs the trial on GitHub's Linux. Each answer counts, so only a fault of the script itself ends it.
set -euo pipefail

root=$(cd "$(dirname "$0")/../../.." && pwd)
place=/opt/measure
results=$place/results.md
measure=$place/measure
unprivileged=kernel.apparmor_restrict_unprivileged_userns
profile=/etc/apparmor.d/bwrap

keep() { tee -a "$results"; }

row() {
	local text
	text=$(tr '\n\t' '  ' <<<"$3" | sed 's/|/\\|/g')
	echo "| $1 | $2 | $text |" | keep
}

# The words of a program and its exit code.
words() {
	local question=$1 output code=0
	shift
	output=$("$@" 2>&1) || code=$?
	row "$question" "exit code $code" "${output:-no output}"
}

both_networks() {
	words "$1: bwrap with \`--share-net\`" bwrap --unshare-all --share-net --ro-bind / / --proc /proc --dev /dev true
	words "$1: bwrap without it" bwrap --unshare-all --ro-bind / / --proc /proc --dev /dev true
	"$measure" -where "$1" trial | keep
	sudo "$measure" -user nobody -where "$1, step user" trial | keep
}

prepare() {
	sudo install -d -m 0755 -o "$(id -u)" "$place"
	cd "$root"
	CGO_ENABLED=0 go build -o "$measure" ./internal/sandbox/measure
	CGO_ENABLED=0 go build -o "$place/tsune" ./cmd/tsune
	go test -c -o "$place/agentrunner.test" ./internal/agentrunner
	cp internal/sandbox/measure/Own.java "$place/"
	git init --quiet "$place/repository"
	git -C "$place/repository" -c user.name=measure -c user.email=measure@example.test commit --quiet --allow-empty -m first
	printf '| Question | Answer | Detail |\n| --- | --- | --- |\n' >"$results"
	row "the machine" "$(uname -r)" "$(. /etc/os-release && echo "$PRETTY_NAME"), $(bwrap --version), package $(dpkg-query -W -f '${Version}' bubblewrap), $(java -version 2>&1 | head -1), $unprivileged was $(sysctl -n "$unprivileged")"
}

network() {
	sudo sysctl -q -w "$unprivileged=0"
	"$measure" start | keep
	sudo "$measure" -user nobody start | keep
	"$measure" -java "$place/Own.java" network | keep
}

times() {
	sudo sysctl -q -w "$unprivileged=0"
	"$measure" -repository "$place/repository" -tsune "$place/tsune" times | keep

	# The real checkpoint, with a bwrap in front that writes down each command.
	mkdir -p "$place/front"
	: >"$place/commands"
	chmod 0666 "$place/commands"
	cat >"$place/front/bwrap" <<-'FRONT'
		#!/bin/bash
		all=("$@")
		while [[ $# -gt 0 && $1 != -- ]]; do shift; done
		{ echo "${2##*/} ${3-} ${4-}" | head -1 >>/opt/measure/commands; } 2>/dev/null
		exec /usr/bin/bwrap "${all[@]}"
	FRONT
	chmod 0755 "$place/front/bwrap"
	local code=0 git
	(cd "$root/internal/agentrunner" && sudo env "PATH=$place/front:$PATH" TSUNE_TEST_PROCESSES=1 "$place/agentrunner.test" \
		-test.run '^TestACheckpointSavesAndRestoresAsTheStepUser$/^sandboxed$' -test.v) >"$place/checkpoint.log" 2>&1 || code=$?
	cat "$place/checkpoint.log"
	git=$(grep -c '^git ' "$place/commands" || true)
	row "one checkpoint, saved and restored by the real code" "$git Git commands" \
		"exit code $code; $(grep -c -- '--- SKIP' "$place/checkpoint.log" || true) skipped; $(wc -l <"$place/commands") starts of bwrap in all; Git: $(sed -n 's/^git --no-pager //p' "$place/commands" | sort | uniq -c | sort -rn | tr -s ' \n' ' ')"
}

docs_profile() {
	awk '/AppArmor profile for bwrap/ { on = 1 } on && /```text/ { p = 1; next } p && /```/ { exit } p { sub(/^   /, ""); print }' "$root/docs/sandbox.md"
}

apparmor() {
	sudo sysctl -q -w "$unprivileged=1"
	row "AppArmor before the profile" "$(sysctl -n "$unprivileged")" "loaded profiles with bwrap: $(sudo grep -i bwrap /sys/kernel/security/apparmor/profiles || echo none); file: $(ls "$profile" 2>/dev/null || echo none)"
	both_networks "AppArmor on, no profile"
	docs_profile | sudo tee "$profile"
	words "load the profile of our docs" sudo apparmor_parser -r "$profile"
	both_networks "AppArmor on, profile of our docs"

	local before
	before=$(sysctl -n user.max_net_namespaces)
	sudo sysctl -q -w user.max_net_namespaces=0
	both_networks "\`user.max_net_namespaces=0\`"
	sudo sysctl -q -w "user.max_net_namespaces=$before"
}

# The base image is the one of deploy/docker/Dockerfile.
container() {
	local image
	image=$(sed -n 's/^FROM \(node:[^ ]*\) AS runner$/\1/p' "$root/deploy/docker/Dockerfile")
	if ! printf 'FROM %s\nRUN apt-get update && apt-get install -y --no-install-recommends bubblewrap\n' "$image" | docker build -q -t measure - >/dev/null; then
		row "a container" "not measured" "the image did not build"
		return
	fi
	local in=(docker run --rm --user 1000:1000 -v "$measure:/measure:ro")
	local open=(--security-opt seccomp=unconfined --security-opt apparmor=unconfined --security-opt systempaths=unconfined)
	words "a container, version" "${in[@]}" measure bwrap --version
	"${in[@]}" measure /measure -where "a container with no option" trial | keep || row "a container with no option" "not measured" "Docker failed"
	"${in[@]}" "${open[@]}" measure /measure -where "a container with the three options" trial | keep || row "a container with the three options" "not measured" "Docker failed"
}

unit() {
	local properties=() line
	while read -r line; do
		properties+=(-p "$line")
	done < <(grep -E '^(UMask|NoNewPrivileges|Protect[A-Za-z]*|Private[A-Za-z]*|Restrict[A-Za-z]*|LockPersonality|CapabilityBoundingSet|AmbientCapabilities)=' "$root/deploy/systemd/tsune-runner.service")
	id measure-runner >/dev/null 2>&1 || sudo useradd --system measure-runner
	sudo systemd-run --quiet --wait --pipe -p User=measure-runner "${properties[@]}" "$measure" -where "the systemd unit" trial 2>&1 | keep || row "the systemd unit" "not measured" "systemd-run failed"
}

"$1"
