/*
page 109

扩展dcl程序, 使他能够处理包含其他成分的声明

例如
  带有函数参数类型的声明
  带有类似于const限定符的声明等

*/

#include <ctype.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "../common-utils/getch-ungetch.c"

#define MAXTOKEN 100

enum { NAME, PARENS, BRACKETS };

enum { NO, YES };

void dcl(void);
void dirdcl(void);
void parmdcl(void);
void dclspec(void);
int isdeclspec(void);
void errmsg(char *msg);
int gettoken(void);
int tokentype;           /* 最后一个记号的类型    */
char token[MAXTOKEN];    /* 最后一个记号字符串    */
char name[MAXTOKEN];     /* 标识符名              */
char datatype[MAXTOKEN]; /* 数据类型为char/int 等 */
char out[1000];          /* 输出串                */
int prevtoken;

// bash ch5-Pointers-and-Arrays/EX5-20-test.sh
int main(void) {
  while (gettoken() != EOF) { /* 该行的第一个记号是数据类型 */
    strcpy(datatype, token);

    while (gettoken() == NAME && isdeclspec() == YES) {
      strcat(datatype, " ");
      strcat(datatype, token);
    }

    prevtoken = YES;
    name[0] = '\0';
    out[0] = '\0';
    dcl();

    if (tokentype != '\n') {
      errmsg("Syntax error\n");
    }

    printf("%s: %s %s\n", name, out, datatype);
  }

  return 0;
}

// parse a declarator
void dcl(void) {
  int ns;
  for (ns = 0; gettoken() == '*';) {
    ns++;
  }

  dirdcl();

  while (ns > 0) {
    strcat(out, " pointer to");
    ns--;
  }
}

// parse a direct declration
void dirdcl(void) {
  int type;

  if (tokentype == '(') {
    dcl();
    if (tokentype != ')') {
      errmsg("error: missing )\n");
    }
  } else if (tokentype == NAME) {
    if (name[0] == '\0') {
      strcpy(name, token);
    }
  } else {
    prevtoken = YES;
  }

  while ((type = gettoken()) == PARENS || type == BRACKETS || type == '(') {
    if (type == PARENS) {
      strcat(out, " function returning");
    } else if (type == '(') {
      strcat(out, " function expecting");
      parmdcl();
      strcat(out, " and returning");
    } else {
      strcat(out, " array");
      strcat(out, token);
      strcat(out, " of");
    }
  }
}

void parmdcl(void) {
  do {
    dclspec();
  } while (tokentype != ')');

  if (tokentype != ')') {
    errmsg("missing ) in parameter declration\n");
  }
}

void dclspec(void) {
  char temp[MAXTOKEN];
  temp[0] = '\0';
  gettoken();

  do {
    if (tokentype != NAME) {
      prevtoken = YES;
      dcl();
    } else if (isdeclspec() == YES) {
      strcat(temp, " ");
      strcat(temp, token);
      gettoken();
    } else {
      errmsg("unknown type in parameter list\n");
    }
  } while (tokentype != ',' && tokentype != ')');

  strcat(out, temp);
  if (tokentype == ',') {
    strcat(out, ",");
  }
}

int isdeclspec(void) {
  static char *specifiers[] = {
      "auto",     "char",     "const",    "double",   "extern",
      "float",    "int",      "long",     "register", "short",
      "signed",   "static",   "typedef",  "unsigned", "void",
      "volatile",
  };
  size_t i;

  for (i = 0; i < sizeof(specifiers) / sizeof(specifiers[0]); i++) {
    if (strcmp(token, specifiers[i]) == 0) {
      return YES;
    }
  }
  return NO;
}

// print error message and indicate avail token
void errmsg(char *msg) {
  printf("%s", msg);
  prevtoken = YES;
}

/* 跳过空格和制表符 */
int gettoken(void) {
  int c;
  char *p = token;

  if (prevtoken == YES) {
    prevtoken = NO;
    return tokentype;
  }

  while ((c = getch()) == ' ' || c == '\t') {
    ;
  }

  if (c == '(') {
    if ((c = getch()) == ')') {
      strcpy(token, "()");
      return tokentype = PARENS;
    } else {
      ungetch(c);
      return tokentype = '(';
    }
  } else if (c == '[') {
    for (*p++ = c; (*p++ = getch()) != ']';) {
      ;
    }

    *p = '\0';
    return tokentype = BRACKETS;
  } else if (isalpha(c)) {
    for (*p++ = c; isalnum(c = getch());) {
      *p++ = c;
    }
    *p = '\0';
    ungetch(c);
    return tokentype = NAME;
  } else {
    return tokentype = c;
  }
}
