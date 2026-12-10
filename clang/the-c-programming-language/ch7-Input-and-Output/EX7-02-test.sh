#!/bin/bash

set -euo pipefail

binary="/tmp/EX7-02-test"
trap 'rm -f "$binary"' EXIT

gcc -Wall -Wextra -Werror -pedantic ch7-Input-and-Output/EX7-02.c \
  -o "$binary"

actual=$(printf 'a\tb\n' | "$binary")
expected='a \011 b \012 '
actual=${actual%$'\n'}

if [[ "$actual" != "$expected" ]]; then
  printf 'expected: %q\nactual:   %q\n' "$expected" "$actual" >&2
  exit 1
fi

echo "ok"
