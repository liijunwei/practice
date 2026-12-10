#!/bin/bash

set -euo pipefail

binary="/tmp/EX5-18-test"
trap 'rm -f "$binary"' EXIT

gcc -Wall -Wextra -Werror -pedantic ch5-Pointers-and-Arrays/EX5-18.c \
  -o "$binary"

actual=$(printf '%s\n' 'int (x' 'char *p' | "$binary")

[[ "$actual" == *"error: missing )"* ]]
[[ "$actual" == *"p:  pointer to char"* ]]

actual=$(printf '%s\n' 'int y[' 'char *p' | "$binary")
[[ "$actual" == *"Syntax error"* ]]

echo "ok"
