#!/bin/bash

set -euo pipefail

binary=".EX6-02-test"
trap 'rm -f "$binary" .EX6-02-actual .EX6-02-expected' EXIT

gcc -Wall -Wextra -pedantic ch6-Structures/EX6-02.c -o "$binary"

input=(
  'int alpha_one;'
  'int alpha_two;'
  'int alpha;'
  'int alphabet;'
  'int beta_node;'
  'int beta_note;'
  'char *text = "alpha_string beta_string";'
  '/* alpha_comment beta_comment */'
)

expected=(
  'alpha_one'
  'alpha_two'
  'beta_node'
  'beta_note'
)

printf '%s\n' "${input[@]}" | "./$binary" > .EX6-02-actual
printf '%s\n' "${expected[@]}" > .EX6-02-expected
diff -u .EX6-02-expected .EX6-02-actual

echo "ok"
