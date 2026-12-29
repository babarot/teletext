#!/usr/bin/env bash
# Record the tapes with VHS into docs/demo, each on a dark and on a light
# background. teletext runs for real, in a copy of demo/tides, with an empty home.
#
# The terminal that VHS films is the web page of ttyd. It can show images, but
# VHS leaves them out, so ttyd is given its page with layer.html added. VHS is
# built here for that: the one of nixpkgs brings a ttyd that cannot be replaced.
#
# Usage: record.sh [NAME...], the names of the tapes, or all
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
names=("$@")
if [ $# = 0 ]; then
	for tape in "$root"/demo/tapes/*.tape; do names+=("$(basename "$tape" .tape)"); done
fi
for name in "${names[@]}"; do
	if [[ ! "$name" =~ ^[a-z-]+$ || ! -f "$root/demo/tapes/$name.tape" ]]; then
		echo "there is no tape $name" >&2
		exit 2
	fi
done

all="$(mktemp -d "${TMPDIR:-/tmp}/teletext-demo.XXXXXX")"
# end stops a process and all that it started: VHS leaves its browser and its
# ttyd behind when it is killed.
end() {
	local child
	for child in $(pgrep -P "$1"); do end "$child"; done
	kill "$1" 2>/dev/null || true
}
clean() {
	local job
	for job in $(jobs -p); do end "$job"; done
	wait
	rm -rf "$all"
}
trap clean EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir -p "$all/bin" "$all/tools" "$root/docs/demo"

# borrow NAME OUTPUT prints the path of a program, from that output of the package
# in nixpkgs where it is missing. The link keeps it from being collected as garbage
# while the tapes are recorded.
borrow() {
	command -v "$1" && return
	nix build --out-link "$all/$1" "nixpkgs#$1^$2"
	ls "$all/$1"*/bin/"$1"
}
ffmpeg="$(borrow ffmpeg bin)"
ttyd="$(borrow ttyd out)"
(cd "$root" && CGO_ENABLED=0 go build -trimpath -o "$all/bin/teletext" .)
GOBIN="$all/tools" go install github.com/charmbracelet/vhs@v0.12.1
ln -s "$ffmpeg" "$all/tools/ffmpeg"

# The page as ttyd serves it, with what draws the images into the recording.
port=$((20000 + RANDOM % 20000))
"$ttyd" --port "$port" --interface 127.0.0.1 true >"$all/ttyd.log" 2>&1 &
serving=$!
curl -s --compressed --retry 20 --retry-delay 1 --retry-connrefused "http://127.0.0.1:$port/" >"$all/page.html"
kill "$serving"
awk -v layer="$root/demo/layer.html" '
	!done && (at = index($0, "</head>")) {
		print substr($0, 1, at - 1)
		while ((getline line <layer) > 0) print line
		print substr($0, at)
		done = 1
		next
	}
	{ print }
	END { if (!done) exit 1 }' "$all/page.html" >"$all/index.html" || {
	echo "the page of ttyd has no head to add to" >&2
	exit 1
}
cat >"$all/tools/ttyd" <<EOF
#!/bin/sh
exec '$ttyd' --index '$all/index.html' "\$@"
EOF
chmod +x "$all/tools/ttyd"

# record NAME LOOK THEME has a folder of its own, so that several can run.
record() {
	local dir="$all/$1-$2" look=8 rest=5
	if [ "$2" = light ]; then look=9 rest=4; fi
	mkdir -p "$dir/home"
	cp -R "$root/demo/tides" "$dir/tides"
	cat >"$dir/start" <<EOF
#!/bin/sh
cd '$dir/tides' && exec env -i HOME='$dir/home' PATH='$all/bin:/usr/bin:/bin' \\
	TERM=xterm-256color COLORTERM=truecolor LANG=en_US.UTF-8 teletext "\$@"
EOF
	chmod +x "$dir/start"
	{
		echo "Output demo.gif"
		echo "Set Theme \"$3\""
		cat "$root/demo/tapes/settings"
		sed -n '/^Set /p' "$root/demo/tapes/$1.tape"
		cat "$root/demo/tapes/begin"
		sed -e '/^Set /d' -e "s/^\(Down.*\) LOOK$/\1 $look/" -e "s/^\(Down.*\) REST$/\1 $rest/" "$root/demo/tapes/$1.tape"
		cat "$root/demo/tapes/end"
	} >"$dir/demo.tape"
	if ! (cd "$dir" && PATH="$all/tools:$PATH" vhs demo.tape) >"$dir/log" 2>&1; then
		cat "$dir/log" >&2
		echo "$1 ($2) could not be recorded" >&2
		return 1
	fi
	cp "$dir/demo.gif" "$root/docs/demo/$1-$2.gif"
	ls -lh "$root/docs/demo/$1-$2.gif"
}

# Not more than the two of a tape at once: VHS loses frames when the machine is
# busy, and the recording then runs too fast.
failed=0
for name in "${names[@]}"; do
	record "$name" dark "Catppuccin Mocha" &
	dark=$!
	record "$name" light "Catppuccin Latte" &
	wait "$dark" || failed=1
	wait $! || failed=1
done
exit "$failed"
