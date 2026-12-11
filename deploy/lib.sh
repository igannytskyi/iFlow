# shellcheck shell=bash
# What the server's tasks share: the site's settings, the secrets from the
# Mac's keychain, and how the server is reached. Sourced, never run.

# The site, from mise.local.toml (not versioned: it is this person's).
: "${IFLOW_DOMAIN:?IFLOW_DOMAIN is not set: put it in mise.local.toml, [env] IFLOW_DOMAIN = \"iflow.example.dev\"}"
IFLOW_ZONE=${IFLOW_ZONE:-${IFLOW_DOMAIN#*.}} # the Cloudflare zone: the domain without its first label
IFLOW_DROPLET=${IFLOW_DROPLET:-iflow}
IFLOW_REGION=${IFLOW_REGION:-ams3}
IFLOW_SIZE=${IFLOW_SIZE:-s-2vcpu-4gb}
IFLOW_IMAGE=${IFLOW_IMAGE:-ubuntu-24-04-x64}

# The key the server is reached with: this machine's own for it, made once.
SSH_KEY=$HOME/.ssh/iflow_ed25519

# The keychain items the tasks read; mise run server:keys puts them there.
KC_DIGITALOCEAN=iflow.digitalocean
KC_CLOUDFLARE=iflow.cloudflare
KC_GITHUB=iflow.github

# secret is what the keychain keeps under $1, or nothing.
secret() { security find-generic-password -s "$1" -w 2>/dev/null || true; }

# need_secret is what the keychain keeps under $1; without it, the task ends.
need_secret() {
	local v
	v=$(secret "$1")
	if [ -z "$v" ]; then
		echo "the keychain has no $1: mise run server:keys" >&2
		exit 1
	fi
	printf %s "$v"
}

# ask prints $1 and reads the person's answer into the variable named $2.
# Keys pressed before the question was put are dropped first: typed while
# a slow step ran, they would otherwise start the answer, and a "y" would
# read as "yy".
ask() {
	if [ -t 0 ]; then
		local mode
		mode=$(stty -g)
		# Reads return at once, with what is waiting or with nothing.
		stty -icanon min 0 time 0
		cat >/dev/null
		stty "$mode"
	fi
	read -r -p "$1" "$2"
}

# digitalocean readies doctl, its token in the environment, never on a
# command line.
digitalocean() {
	DIGITALOCEAN_ACCESS_TOKEN=$(need_secret "$KC_DIGITALOCEAN")
	export DIGITALOCEAN_ACCESS_TOKEN
}

# cloudflare calls Cloudflare's API: $1 the method, $2 the path, $3 the body
# if any. The token goes to curl on its standard input, never as an
# argument, where every process could read it.
cloudflare() {
	local token
	token=$(need_secret "$KC_CLOUDFLARE")
	printf 'header = "Authorization: Bearer %s"\n' "$token" |
		curl -fsS -K - -X "$1" -H "Content-Type: application/json" \
			${3:+--data "$3"} "https://api.cloudflare.com/client/v4$2"
}

# github calls GitHub's API: $1 the path. The token goes to curl on its
# standard input, as Cloudflare's does.
github() {
	local token
	token=$(need_secret "$KC_GITHUB")
	printf 'header = "Authorization: Bearer %s"\n' "$token" |
		curl -fsS -K - -H "Accept: application/vnd.github+json" "https://api.github.com$1"
}

# server_ip is the droplet's address, or nothing where there is none.
server_ip() {
	doctl compute droplet list --tag-name iflow --format Name,PublicIPv4 --no-header |
		awk -v n="$IFLOW_DROPLET" '$1 == n { print $2 }'
}

# on runs a command on the server, as root.
on() {
	ssh -i "$SSH_KEY" -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new \
		-o ConnectTimeout=10 "root@$IP" "$@"
}

# as_iflow runs a command on the server as the service's user, in a login
# shell, with mise.
as_iflow() { on "cd /home/iflow && sudo -u iflow -H bash -lc $(printf %q "$1")"; }

# repo is where the server fetches iFlow from: this checkout's origin, over
# HTTPS (it is public; the server holds no key to it).
repo() {
	git remote get-url origin | sed -E 's#^git@([^:]+):#https://\1/#'
}

# pushed is this checkout's commit, which must be on origin: the server
# fetches it from there.
pushed() {
	git fetch -q origin
	local c
	c=$(git rev-parse HEAD)
	if [ -z "$(git branch -r --contains "$c")" ]; then
		echo "this checkout's commit $c is not pushed: the server fetches it from origin" >&2
		exit 1
	fi
	printf %s "$c"
}

# build_there checks out commit $1 in the service's checkout, puts in the
# tools its mise.toml pins, and builds it as the server runs it.
build_there() {
	as_iflow "set -euo pipefail
		[ -d ~/iflow ] || git clone -q $(repo) ~/iflow
		cd ~/iflow
		git fetch -q origin
		git checkout -q --detach $1
		mise trust -q
		mise install -q
		mise run -q server:build"
}

# wait_idle waits until the service the command it is given asks — "iflow
# service busy", here or there — says no run is at work: a restart cuts a
# run in the middle of what it does, while one waiting on the person is
# kept whole. A build without busy (exit 2) is not waited on.
wait_idle() {
	local said rc
	while :; do
		set +e
		said=$("$@" 2>&1)
		rc=$?
		set -e
		[ "$rc" -eq 1 ] || return 0
		echo "$said; waiting until it waits on the person or ends"
		sleep 30
	done
}

# install_units puts the service's unit and Caddy's configuration in place
# and has both take them: the service restarted keeps its runs, and the
# new one carries them on.
install_units() {
	on 'cat > /etc/systemd/system/iflow.service' <deploy/iflow.service
	sed "s/^DOMAIN /$IFLOW_DOMAIN /" deploy/Caddyfile | on 'cat > /etc/caddy/Caddyfile'
	# The site's page, put in place whole: a reader never sees half of it.
	COPYFILE_DISABLE=1 tar -C deploy/site -cf - . | on 'rm -rf /srv/iflow.new && mkdir -p /srv/iflow.new &&
		tar -C /srv/iflow.new -xf - --no-same-owner --warning=no-unknown-keyword && chmod -R a+rX /srv/iflow.new &&
		rm -rf /srv/iflow.old && { [ ! -d /srv/iflow ] || mv /srv/iflow /srv/iflow.old; } &&
		mv /srv/iflow.new /srv/iflow && rm -rf /srv/iflow.old'
	on 'systemctl daemon-reload && systemctl enable -q iflow && systemctl restart iflow && systemctl reload-or-restart caddy'
}
