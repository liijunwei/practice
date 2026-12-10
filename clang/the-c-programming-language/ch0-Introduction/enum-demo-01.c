#include <stdio.h>

enum escapes {
  BELL = '\a',
  BACKSPACE = '\b',
  TAB = '\t',
  NEWLINE = '\n',
  VTAB = '\v',
  RETURN = '\r',
};

enum months {
  JAN = 1,
  FEB,
  MAR,
  APR,
  MAY,
  JUN,
  JUL,
  AUG,
  SEP,
  OCT,
  NOV,
  DEC,
};

int main(void) {
  printf("escapes: BELL=%d BACKSPACE=%d TAB=%d NEWLINE=%d VTAB=%d RETURN=%d\n",
         BELL, BACKSPACE, TAB, NEWLINE, VTAB, RETURN);
  printf("months: JAN=%d FEB=%d ... DEC=%d\n", JAN, FEB, DEC);
  return 0;
}
