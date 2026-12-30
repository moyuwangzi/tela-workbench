#!/bin/sh
# Prints the license of every Go module built into the workbench binary (their notices must ship with it).
# Run from the repository root: scripts/third-party-licenses.sh > THIRD_PARTY_LICENSES.txt
set -e
GO=${GO:-go}
echo "Tela 片场 (tela-workbench) includes the following third-party Go modules."
echo "The web page bundles Vue, vue-router and Pinia (MIT); their notices are in the page's files."
cat <<'EOF_ICONS'
The two arrow icons in the page's prompt editor are from Feather (by way of Lucide, https://lucide.dev), MIT License:

Copyright (c) 2013-present Cole Bemis

Permission is hereby granted, free of charge, to any person obtaining a copy of this software and associated
documentation files (the "Software"), to deal in the Software without restriction, including without limitation
the rights to use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of the Software, and
to permit persons to whom the Software is furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all copies or substantial portions of
the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO
THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF
CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS
IN THE SOFTWARE.
EOF_ICONS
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
