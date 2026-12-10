/*
page 119

ch6-Structures/keyword-count-demo0.c 里的getword函数不能正确处理
下划线/字符串常量/注释/预处理器控制指令 请编写一个更完善的getword函数

*/

#include <ctype.h>
#include <stdio.h>
#include <string.h>

#include "../common-utils/getch-ungetch.c"

struct key {
  char *word;
  int count;
} keytab[] = {
    {"auto", 0},     {"break", 0},    {"case", 0},     {"char", 0},
    {"const", 0},    {"continue", 0}, {"default", 0},  {"do", 0},
    {"double", 0},   {"else", 0},     {"enum", 0},     {"extern", 0},
    {"float", 0},    {"for", 0},      {"goto", 0},     {"if", 0},
    {"int", 0},      {"long", 0},     {"register", 0}, {"return", 0},
    {"short", 0},    {"signed", 0},   {"sizeof", 0},   {"static", 0},
    {"struct", 0},   {"switch", 0},   {"typedef", 0},  {"union", 0},
    {"unsigned", 0}, {"void", 0},     {"volatile", 0}, {"while", 0},
};

#define NKEYS (sizeof(keytab) / sizeof(struct key)) /* keytab中关键字的个数 */
#define MAXWORD 100

int getword(char *word, int limit);
int binsearch(char *word, struct key tab[], int n);

// gcc ch6-Structures/EX6-01.c && cat ch6-Structures/keyword-count-sample.md |
// ./a.out
int main(void) {
  int n;
  char word[MAXWORD];

  while (getword(word, MAXWORD) != EOF) {
    if (isalpha(word[0])) {
      if ((n = binsearch(word, keytab, NKEYS)) >= 0) {
        keytab[n].count++;
      }
    }
  }

  for (n = 0; n < (int)NKEYS; n++) {
    if (keytab[n].count > 0) {
      printf("%4d %s\n", keytab[n].count, keytab[n].word);
    }
  }

  return 0;
}

/* get next word or character from input */
/* 每调用一次该函数, 将读入一个单词,
 * 并将其复制到名字为该函数的第一个参数的数组中 */
int getword(char *word, int limit) {
  int c;
  int d;
  int previous;
  char *w = word;

  while ((c = getch()) != EOF) {
    if (isspace(c)) {
      continue;
    }

    if (isalpha(c) || c == '_' || c == '#') {
      *w++ = c;
      while (--limit > 0 && (d = getch()) != EOF) {
        if (!isalnum(d) && d != '_') {
          ungetch(d);
          break;
        }
        *w++ = d;
      }

      *w = '\0';
      return word[0];
    }

    if (c == '\'' || c == '"') {
      while ((d = getch()) != EOF && d != c) {
        if (d == '\\') {
          getch();
        }
      }
      continue;
    }

    if (c == '/') {
      if ((d = getch()) == '*') {
        previous = 0;
        while ((d = getch()) != EOF &&
               (previous != '*' || d != '/')) {
          previous = d;
        }
      } else if (d == '/') {
        while ((d = getch()) != EOF && d != '\n') {
          ;
        }
      } else if (d != EOF) {
        ungetch(d);
      }
      continue;
    }

    *w++ = c;
    *w = '\0';
    return c;
  }

  *w = '\0';
  return EOF;
}

int binsearch(char *word, struct key tab[], int n) {
  int low = 0;
  int mid;
  int high = n - 1;

  int cond;

  while (low <= high) {
    mid = (low + high) >> 1;

    if ((cond = strcmp(word, tab[mid].word)) < 0) {
      high = mid - 1;
    } else if (cond > 0) {
      low = mid + 1;
    } else {
      return mid;
    }
  }

  return -1;
}
