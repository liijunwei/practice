#include <stdio.h>

/*
page 91

*/

// 将指针t指向的字符串复制到指针s指向的位置(使用数组下标实现)
void custom_strcpy(char *s, const char *t) {
  // 一元运算符 */& 的优先级比算术运算符高
  while ((*s++ = *t++) != '\0') {
    ;
  }

  // 赋值表达式的值就是赋进去的字符，而 '\0' 的值就是 0。
  // 因此 while (*s++ = *t++) 也等价，且会在复制结束符后停止。
}

int main(void) {
  char strbuf[100] = "";
  const char *strptr = "99 bottles of oop";

  printf("strbuf(before): %s\n", strbuf);

  custom_strcpy(strbuf, strptr);
  printf("strbuf(after): %s\n", strbuf);

  return 0;
}
