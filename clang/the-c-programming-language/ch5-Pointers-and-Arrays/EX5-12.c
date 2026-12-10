#include <stdio.h>
#include <stdlib.h>
#include <string.h>

/*
page 102

entab -m +n：制表符从第 m 列开始，每隔 n 列停止。
程序名包含 detab 时执行反向转换，否则执行 entab。
*/

static int is_stop(int column, int start, int step) {
  return column >= start && (column - start) % step == 0;
}

static int next_stop(int column, int start, int step) {
  do {
    column++;
  } while (!is_stop(column, start, step));
  return column;
}

static void entab(int start, int step) {
  int c;
  int column = 1;
  int spaces = 0;

  while ((c = getchar()) != EOF) {
    if (c == ' ') {
      column++;
      if (is_stop(column, start, step)) {
        putchar('\t');
        spaces = 0;
      } else {
        spaces++;
      }
      continue;
    }

    while (spaces-- > 0) {
      putchar(' ');
    }
    spaces = 0;
    putchar(c);

    if (c == '\n') {
      column = 1;
    } else if (c == '\t') {
      column = next_stop(column, start, step);
    } else {
      column++;
    }
  }
}

static void detab(int start, int step) {
  int c;
  int column = 1;

  while ((c = getchar()) != EOF) {
    if (c == '\t') {
      do {
        putchar(' ');
        column++;
      } while (!is_stop(column, start, step));
    } else {
      putchar(c);
      column = c == '\n' ? 1 : column + 1;
    }
  }
}

int main(int argc, char const *argv[]) {
  int start = 1;
  int step = 8;
  int expand;
  int i;

  const char *name = strrchr(argv[0], '/');
  name = name == NULL ? argv[0] : name + 1;
  expand = strstr(name, "detab") != NULL;

  for (i = 1; i < argc; i++) {
    if (argv[i][0] == '-' && argv[i][1] >= '0' && argv[i][1] <= '9') {
      start = atoi(argv[i] + 1);
    } else if (argv[i][0] == '+' && argv[i][1] >= '0' &&
               argv[i][1] <= '9') {
      step = atoi(argv[i] + 1);
    } else {
      fprintf(stderr, "usage: %s [-start] [+step]\n", name);
      return 1;
    }
  }

  if (start < 1 || step < 1) {
    fprintf(stderr, "start and step must be positive\n");
    return 1;
  }

  if (expand) {
    detab(start, step);
  } else {
    entab(start, step);
  }
  return 0;
}
