#include <stdio.h>
#include <string.h>
#define MAXLINE 100

int custom_getline(char line[], int lim);
void copy(char to[], char from[]);

// page 29
// 打印最长的输出行

int main(void) {
  int len;
  int max;
  char line[MAXLINE];
  char longest[MAXLINE];

  max = 0;
  while ((len = custom_getline(line, MAXLINE)) > 0) {
    if (len > max) {
      max = len;
      copy(longest, line);
    }
  }

  if (max > 0) {
    printf("longest exists: %s", longest);
    if (longest[0] != '\0' && longest[strlen(longest) - 1] != '\n') {
      putchar('\n');
    }
  }

  return 0;
}

int custom_getline(char s[], int lim) {
  int c;
  int i = 0;
  int length = 0;

  while ((c = getchar()) != EOF && c != '\n') {
    if (i < lim - 1) {
      s[i++] = c;
    }
    ++length;
  }

  if (c == '\n') {
    if (i < lim - 1) {
      s[i++] = c;
    }
    ++length;
  }

  s[i] = '\0';
  return length;
}

void copy(char to[], char from[]) {
  int i;
  i = 0;

  while ((to[i] = from[i]) != '\0') {
    ++i;
  }
}
