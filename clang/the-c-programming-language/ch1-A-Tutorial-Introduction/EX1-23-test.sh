#!/bin/bash

set -euo pipefail

binary=".EX1-23-test"
trap 'rm -f "$binary"' EXIT

cc -Wall -Wextra -pedantic ch1-A-Tutorial-Introduction/EX1-23.c -o "$binary"

input=(
  'int x; // line comment'
  'char *s = "// not a comment"; /* block comment */'
  "char slash = '/'; char star = '*';"
  'char *t = "/* not a comment */";'
)

expected=(
  'int x; '
  'char *s = "// not a comment"; '
  "char slash = '/'; char star = '*';"
  'char *t = "/* not a comment */";'
)

printf '%s\n' "${input[@]}" | "./$binary" > .EX1-23-actual
printf '%s\n' "${expected[@]}" > .EX1-23-expected
diff -u .EX1-23-expected .EX1-23-actual

rm -f .EX1-23-actual .EX1-23-expected
echo "ok"
