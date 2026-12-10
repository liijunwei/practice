#include <stdio.h>
#include <string.h>

// page 22

// 编写程序, 删除每个输入行末尾的空格及制表符, 并删除完全是空格的行

int custom_getline(char s[], int limit);
int remove_blank(char s[]);
#define LENTH_MAX 1000

int main(void) {
  char buffer[LENTH_MAX];

  while (custom_getline(buffer, LENTH_MAX) > 0) {
    if (remove_blank(buffer) > 0) {
      printf("%s", buffer);
    }
  }

  return 0;
}

int custom_getline(char s[], int limit) {
  int c;
  int i;

  for (i = 0; i < limit - 1 && (c = getchar()) != EOF && c != '\n'; ++i) {
    s[i] = c;
  }

  if (c == '\n') {
    s[i] = c;
    ++i;
  }

  s[i] = '\0';

  return i;
}

int remove_blank(char s[]) {
  int i = strlen(s);

  if (i > 0 && s[i - 1] == '\n') {
    --i;
  }

  while (i > 0 && (s[i - 1] == ' ' || s[i - 1] == '\t')) {
    --i;
  }

  if (i > 0) {
    s[i++] = '\n';
  }
  s[i] = '\0';
  return i;
}
