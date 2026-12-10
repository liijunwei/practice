#include <stdio.h>
#include <string.h>

/*
page 68

以上介绍的getch和ungetch函数不能正确地处理压回的EOF
考虑压回EOF时应该如何处理, 请实现你的设计方案

*/

#include <assert.h>
#include <string.h>

#define BUFSIZE 100
int buf[BUFSIZE]; // char buf[BUFSIZE] -> int buf[BUFSIZE]
int bufp = 0;

int getch(void) { return (bufp > 0) ? buf[--bufp] : getchar(); }

void ungetch(int c) {
  if (bufp >= BUFSIZE) {
    printf("Ungetch, too many characters\n");
  } else {
    buf[bufp++] = c;
  }
}

int main(void) {
  const char text[] = "hello";
  int i;
  int c;

  // int 缓冲区可以原样保存 EOF(-1)，不会和某个合法字符编码混淆。
  for (i = (int)strlen(text); i > 0; i--) {
    ungetch(text[i - 1]);
  }

  while (bufp > 0) {
    putchar(getch());
  }
  putchar('\n');

  ungetch(EOF);
  c = getch();
  assert(c == EOF);
  assert(bufp == 0);

  return 0;
}
