#!/bin/bash

set -euo pipefail

entab_bin="/tmp/EX5-12-entab-test"
detab_bin="/tmp/EX5-12-detab-test"
trap 'rm -f "$entab_bin" "$detab_bin"' EXIT

gcc -Wall -Wextra -Werror -pedantic ch5-Pointers-and-Arrays/EX5-12.c \
  -o "$entab_bin"
cp "$entab_bin" "$detab_bin"

diff -u <(printf '\tX\n') <(printf '        X\n' | "$entab_bin")
diff -u <(printf '\tX\n') <(printf '   X\n' | "$entab_bin" -4 +8)
diff -u <(printf '        X\n') <(printf '\tX\n' | "$detab_bin")
diff -u <(printf '   X\n') <(printf '\tX\n' | "$detab_bin" -4 +8)

echo "ok"
