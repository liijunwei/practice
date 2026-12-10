/*
page 129

第8章的存储分配程序将说明如何使用联合来强制一个变量在特定类型的存储边界上对齐

*/

#include <stdio.h>

#define NSYM 10

union u_tag {
  int ival;
  float fval;
  char *svar;
} u;

struct {
  char *name;
  int flags;
  int utype;
  union {
    int ival;
    float fval;
    char *svar;
  } u;
} systab[NSYM];

int main(void) {
  union u_tag value;

  value.ival = 42;
  printf("as int:   %d\n", value.ival);

  value.fval = 3.5f;
  printf("as float: %.1f\n", value.fval);

  value.svar = "union";
  printf("as string: %s\n", value.svar);

  // 所有成员共享同一地址，联合的大小和对齐满足最大的成员。
  printf("union size: %zu\n", sizeof(value));
  return 0;
}
