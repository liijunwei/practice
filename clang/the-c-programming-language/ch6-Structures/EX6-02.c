/*
page 125

编写一个程序, 用以读入一个C语言程序, 并按字母表顺序分组打印变量名,
要求每一组内各变量的前6个字符相同, 其余字符不同 字符串和注释的单词不予考虑
请将'6'作为一个可在命令行中设定的参数

*/

#include <ctype.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "../common-utils/getch-ungetch.c"

struct tnode {
  char *word;
  int match;
  struct tnode *left;
  struct tnode *right;
};

#define MAXWORD 100
#define DEFAULT_NUM 6
enum { NO, YES };

struct tnode *addtreex(struct tnode *, char *, int, int *);
void treeprint(struct tnode *);
int getword(char *, int);

/* bash ch6-Structures/EX6-02-test.sh */
/* print in alphabetic order each group of variable names */
/* identical in the first num characters (default 6) */
int main(int argc, char const *argv[]) {
  struct tnode *root;
  char word[MAXWORD];
  int found = NO;
  int num;

  if (argc > 2 || (argc == 2 && argv[1][0] != '-')) {
    fprintf(stderr, "usage: %s [-num]\n", argv[0]);
    return 1;
  }

  num = argc == 2 ? atoi(argv[1] + 1) : DEFAULT_NUM;
  if (num <= 0) {
    fprintf(stderr, "num must be positive\n");
    return 1;
  }

  root = NULL;

  while (getword(word, MAXWORD) != EOF) {
    if (isalpha(word[0]) && strlen(word) >= (size_t)num) {
      root = addtreex(root, word, num, &found);
    }

    found = NO;
  }

  treeprint(root);

  return 0;
}

struct tnode *talloc(void) {
  return (struct tnode *)malloc(sizeof(struct tnode));
}

char *custom_strdup(char *s) {
  char *p;

  p = (char *)malloc(strlen(s) + 1);
  if (p != NULL) {
    strcpy(p, s);
  }

  return p;
}

// compare full words while marking pairs equal up to num characters
int compare(char *s, struct tnode *p, int num, int *found) {
  int i;

  int cond = strcmp(s, p->word);

  for (i = 0; i < num && s[i] != '\0' && p->word[i] != '\0' &&
              s[i] == p->word[i];
       i++) {
    ;
  }

  if (i == num && cond != 0) {
    *found = YES;
    p->match = YES;
  }

  return cond;
}

struct tnode *addtreex(struct tnode *p, char *w, int num, int *found) {
  int cond;

  if (p == NULL) {
    p = talloc();
    p->word = custom_strdup(w);
    p->match = *found;
    p->left = NULL;
    p->right = NULL;
  } else if ((cond = compare(w, p, num, found)) < 0) {
    p->left = addtreex(p->left, w, num, found);
  } else if (cond > 0) {
    p->right = addtreex(p->right, w, num, found);
  }

  return p;
}

int getword(char *word, int limit) {
  int c;
  int d;
  int previous;
  char *w = word;

  while ((c = getch()) != EOF) {
    if (isspace(c)) {
      continue;
    }

    if (isalpha(c) || c == '_') {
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

void treeprint(struct tnode *p) {
  if (p != NULL) {
    treeprint(p->left);
    if (p->match) {
      printf("%s\n", p->word);
    }
    treeprint(p->right);
  }
}
