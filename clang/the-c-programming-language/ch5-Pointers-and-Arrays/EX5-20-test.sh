#!/bin/bash

set -euo pipefail

binary=".EX5-20-test"
trap 'rm -f "$binary"' EXIT

gcc -Wall -Wextra -pedantic ch5-Pointers-and-Arrays/EX5-20.c -o "$binary"

check() {
  local declaration=$1
  local expected=$2
  local actual

  actual=$(printf '%s\n' "$declaration" | "./$binary")

  if [ "$actual" == "$expected" ]; then
    echo "$declaration # ok"
  else
    echo "$declaration # not ok: expected '$expected', got '$actual'" >&2
    return 1
  fi
}

check 'int (*daytab)[13]' 'daytab:  pointer to array[13] of int'
check 'int *daytab[13]' 'daytab:  array[13] of pointer to int'
check 'void *comp()' 'comp:  function returning pointer to void'
check 'void (*comp)()' 'comp:  pointer to function returning void'
check 'char (*(*x())[])()' 'x:  function returning pointer to array[] of pointer to function returning char'
check 'char (*(*x[3])())[5]' 'x:  array[3] of pointer to function returning pointer to array[5] of char'
check 'void *(*comp)(int *, char *, int (*fnc)())' 'comp:  pointer to function expecting pointer to int, pointer to char, pointer to function returning int and returning pointer to void'
check 'const char *p' 'p:  pointer to const char'
check 'static char demo' 'demo:  static char'

echo "ok"
