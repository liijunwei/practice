#!/bin/bash

set -euo pipefail

binary="/tmp/EX6-06-test"
trap 'rm -f "$binary"' EXIT

gcc -Wall -Wextra -Werror -pedantic ch6-Structures/EX6-06.c -o "$binary"

actual=$("$binary" < ch6-Structures/EX6-06.sample.c)
expected='intmain(intargc,charconst*argv[]){printf("SIZE: %d\n",100);printf("DATE: %s\n","20220203");return0;}'

if [[ "$actual" != "$expected" ]]; then
  printf 'expected: %s\nactual:   %s\n' "$expected" "$actual" >&2
  exit 1
fi

echo "ok"
