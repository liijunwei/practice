#include <stdio.h>
#include <string.h>

// page 22

// 修改打印最长文本行的main函数, 使之可以打印任意长度的输入行的长度,
// 并尽可能多地打印文本

// 将输入的行读入s, 并返回其长度
int custom_getline(char s[], int limit);
// 字符数组复制
void custom_copy(char to[], char from[]);

#define MAXLINE 1000 // 允许的输入行的最大长度

int main(void) {
  int len;               /* 当前行长度 */
  int max = 0;           /* 目前为止发现的最长行的长度 */
  char line[MAXLINE];    /* 当前的输入行 */
  char longest[MAXLINE]; /* 保存最长的行 */

  while ((len = custom_getline(line, MAXLINE)) > 0) {
    if (len > max) {
      max = len;
      custom_copy(longest, line);
    }
  }

  if (max > 0) {
    printf("----------longest---------\n");
    printf("%s", longest);
    if (longest[0] != '\0' && longest[strlen(longest) - 1] != '\n') {
      putchar('\n');
    }
  }

  return 0;
}

int custom_getline(char s[], int limit) {
  int c;
  int i = 0;
  int length = 0;

  while ((c = getchar()) != EOF && c != '\n') {
    if (i < limit - 1) {
      s[i++] = c;
    }
    ++length;
  }

  if (c == '\n') {
    if (i < limit - 1) {
      s[i++] = c;
    }
    ++length;
  }

  s[i] = '\0';
  return length;
}

void custom_copy(char to[], char from[]) {
  int i = 0;

  while ((to[i] = from[i]) != '\0') {
    ++i;
  }
}
