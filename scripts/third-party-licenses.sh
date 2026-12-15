#!/bin/sh
# Prints the license of every Go module built into the workbench binary (their notices must ship with it).
# Run from the repository root: scripts/third-party-licenses.sh > THIRD_PARTY_LICENSES.txt
set -e
GO=${GO:-go}
echo "Tela 片场 (tela-workbench) includes the following third-party Go modules."
echo "The web page bundles Vue, vue-router and Pinia (MIT); their notices are in the page's files."
$GO list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/workbench | sort -u |
while read -r path version dir; do
	echo
	echo "================================================================================"
	echo "$path $version"
	echo "================================================================================"
	found=
	for f in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE*; do
		[ -f "$f" ] || continue
		cat "$f"; echo; found=1
	done
	[ -n "$found" ] || { echo "no license file found in $dir" >&2; exit 1; }
done
