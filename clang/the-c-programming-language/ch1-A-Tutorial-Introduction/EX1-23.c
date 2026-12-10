#include <stdio.h>

// page 25

/*
编写一个删除C语言程序中所有的注释语句
要正确处理带引号的字符串与字符常量
在C语言程序中，注释不允许嵌套
*/

void rcomment(int c);
void in_comment(void);
void echo_quote(int c);

// remove all comments from a valid c program
int main(void) {
  int c;
  while ((c = getchar()) != EOF) {
    rcomment(c);
  }

  return 0;
}

// 原来去除注释, 使用递归实现的吗?

// read each character, remove the comments
void rcomment(int c) {
  int d;

  if (c == '/') {
    if ((d = getchar()) == '*') {
      in_comment(); // beginning of comment
    } else if (d == '/') {
      while ((d = getchar()) != '\n' && d != EOF) {
        ;
      }
      if (d == '\n') {
        putchar(d);
      }
    } else {
      putchar(c); // not a comment
      if (d != EOF) {
        putchar(d);
      }
    }
  } else if (c == '\'' || c == '"') {
    echo_quote(c); // quote begins
  } else {
    putchar(c); // not a comment
  }
}

// inside of a valid comment
void in_comment(void) {
  int c;
  int d;

  if ((c = getchar()) == EOF || (d = getchar()) == EOF) {
    return;
  }

  while ((c != '*' || d != '/') && d != EOF) { // search for end
    c = d;
    d = getchar();
  }
}

// echo characters within quotes
void echo_quote(int c) {
  int d;

  putchar(c);
  while ((d = getchar()) != c && d != EOF) { // search for end
    putchar(d);
    if (d == '\\') {
      if ((d = getchar()) == EOF) {
        return;
      }
      putchar(d); // ignore escape seq
    }
  }

  if (d != EOF) {
    putchar(d);
  }
}
