#!/usr/bin/env bash
# Runs a disposable Cronice server for the acceptance tests, from the release asset of a pinned version.
#
#   scripts/cronice-test-server.sh start DIR   download, verify, configure and start Cronice in DIR (must not exist)
#   scripts/cronice-test-server.sh stop DIR    stop it
#
# `start` prints the environment of the tests (CRONICE_ENDPOINT, CRONICE_API_KEY) as `export` lines.
# The scheduler is off, so no event runs, release sources never reach GitHub, and the server listens on
# 127.0.0.1 only. Never point the tests at a server that holds real events.
set -euo pipefail

VERSION=1.6.0
SHA256=ebbc26b870afc9b74bbb24e39bbdb4c11b015cbff94154762b2800c61ca57ccc
PORT=${CRONICE_TEST_PORT:-3912}

usage() { echo "usage: $0 start|stop DIR" >&2; exit 2; }
[ $# -eq 2 ] || usage
cmd=$1
dir=$2

case "$cmd" in
start)
	[ ! -e "$dir" ] || { echo "$dir already exists" >&2; exit 1; }
	mkdir -p "$dir"
	dir=$(cd "$dir" && pwd)
	umask 077
	curl -sSfL -o "$dir/cronice.tar.gz" \
		"https://github.com/BeerSolutions/Cronice/releases/download/v$VERSION/cronice-$VERSION.tar.gz"
	# The checksum is pinned here, not read from the release: whoever could replace the asset could replace that too.
	echo "$SHA256  $dir/cronice.tar.gz" | sha256sum -c --quiet
	mkdir "$dir/cronice"
	tar -xzf "$dir/cronice.tar.gz" -C "$dir/cronice" --strip-components=1
	cd "$dir/cronice"
	mkdir conf
	cp -r sample_conf/* conf/

	api_key=$(openssl rand -hex 16)
	jq --arg secret "$(openssl rand -hex 24)" --arg releases "$dir/releases" --argjson port "$PORT" '
		.secret_key = $secret
		| .base_app_url = "http://127.0.0.1:\($port)"
		| .WebServer.http_port = $port
		| .WebServer.http_bind_address = "127.0.0.1"
		| .releases.base_dir = $releases
		| .releases.github.api_url = "http://127.0.0.1:9"
		| .identity_issuer = "https://issuer.example.test"
	' sample_conf/config.json > conf/config.json

	# An administrator key that manages the objects of the provider (managed_by "terraform"), the scheduler off,
	# and a Plugin whose jobs run as another user, which events with a workload identity need
	# (docs/WorkloadIdentity.md, "Job User").
	jq --arg key "$api_key" '
		.storage += [
			[ "put", "global/state", { "enabled": 0, "cursors": {} } ],
			[ "listPush", "global/api_keys", { "id": "kacctest", "key": $key, "active": 1, "title": "acceptance tests",
				"description": "", "manages": "terraform", "privileges": { "admin": 1 }, "username": "admin",
				"created": 0, "modified": 0 } ],
			[ "listPush", "global/plugins", ((.storage[] | select(.[0] == "listPush" and .[1] == "global/plugins"
				and .[2].id == "shellplug") | .[2]) + { "id": "identityplug", "title": "Shell Script (identity)", "uid": "nobody" }) ]
		]
	' sample_conf/setup.json > conf/setup.json

	node bin/storage-cli.js setup > "$dir/setup.log" 2>&1
	nohup node lib/main.js --debug --debug_level 3 --echo --master > "$dir/cronice.log" 2>&1 &
	echo $! > "$dir/cronice.pid"

	for _ in $(seq 60); do
		if curl -sSf -o /dev/null -H @<(printf 'X-API-Key: %s\n' "$api_key") \
			"http://127.0.0.1:$PORT/api/app/get_categories/v1" 2>/dev/null; then
			echo "export CRONICE_ENDPOINT=http://127.0.0.1:$PORT"
			echo "export CRONICE_API_KEY=$api_key"
			exit 0
		fi
		sleep 1
	done
	echo "Cronice did not start, see $dir/cronice.log" >&2
	exit 1
	;;
stop)
	pid=$(cat "$dir/cronice.pid")
	kill "$pid"
	for _ in $(seq 30); do
		kill -0 "$pid" 2>/dev/null || exit 0
		sleep 1
	done
	echo "Cronice (pid $pid) did not stop" >&2
	exit 1
	;;
*)
	usage
	;;
esac
