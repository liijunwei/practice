#include <ctype.h>
#include <stdio.h>

#include "../common-utils/getch-ungetch.c"
#include "../common-utils/print-array.c"

/*
page 83

ch5-Pointers-and-Arrays/getint-demo.c
上面的例子中,如果符号 '+' '-' 后面紧跟的不是数字,
getint函数会把符号视为数字0的有效表达式 修改该函数,将这种+ -
符号重新协会到输入流中

getch 从输入流取一个字符，ungetch 把它放回去供下一次读取。
旧实现先把 *pn 设为 0；符号后没有数字时循环不执行，却仍按成功返回，
于是调用者把 pn 中的 0 当成了刚读到的整数。

*/

#define ARR_SIZE 10

int getint(int *pn) {
  int c;
  int d;
  int sign;

  while (isspace(c = getch())) {
    ;
  }

  if (c == EOF) {
    return EOF;
  }

  if (!isdigit(c) && c != EOF && c != '+' && c != '-') {
    ungetch(c); // 输入不是数字
    return 0;
  }

  sign = (c == '-') ? -1 : 1;
  if (c == '+' || c == '-') { // only run once if the input is appropriate
    d = c;                    // remember sign char
    if (!isdigit(c = getch())) {
      if (c != EOF) {
        ungetch(c); // push back non-digit
      }

      ungetch(d); // push back sign char
      return 0;
    }
  }

  for (*pn = 0; isdigit(c); c = getch()) {
    *pn = 10 * (*pn) + (c - '0');
  }

  *pn *= sign;

  if (c != EOF) {
    ungetch(c);
  }

  return 1;
}

int main(void) {
  int n;
  int status;
  int array[ARR_SIZE];

  for (n = 0; n < ARR_SIZE; n++) {
    array[n] = 0;
  }

  for (n = 0; n < ARR_SIZE; n++) {
    status = getint(&array[n]);
    if (status != 1) {
      break;
    }
  }
  print_int_array(array, ARR_SIZE);

  return 0;
}
