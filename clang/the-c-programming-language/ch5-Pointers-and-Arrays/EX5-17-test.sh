#!/bin/bash

set -euo pipefail

binary="/tmp/EX5-17-test"
trap 'rm -f "$binary"' EXIT

gcc -Wall -Wextra -Werror -pedantic ch5-Pointers-and-Arrays/EX5-17.c \
  -o "$binary"

diff -u <(printf '%s\n' 'a 1' 'b 2' 'c 3') \
  <(printf '%s\n' 'c 3' 'a 1' 'b 2' | "$binary" +0 -1)

diff -u <(printf '%s\n' 'beta 2' 'gamma 10' 'alpha 30') \
  <(printf '%s\n' 'alpha 30' 'beta 2' 'gamma 10' | "$binary" -n +6 -8)

diff -u <(printf '%s\n' 'alpha 30' 'gamma 10' 'beta 2') \
  <(printf '%s\n' 'alpha 30' 'beta 2' 'gamma 10' | "$binary" -nr +6 -8)

diff -u <(printf '%s\n' 'a!' '.b' '?c') \
  <(printf '%s\n' '.b' 'a!' '?c' | "$binary" -d)

echo "ok"
