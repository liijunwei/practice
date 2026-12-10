/*
page 150

*/

#include <stdio.h>
#include <unistd.h>

/* read 不必一次读满缓冲区；内核返回当前可用字节数，循环会继续读取。 */

int main(void) {
  char buf[BUFSIZ];
  int n;

  printf("BUFSIZ %d\n", BUFSIZ);

  int fd_stdin = 0;
  int fd_stdout = 1;

  while ((n = read(fd_stdin, buf, sizeof(buf))) > 0) {
    write(fd_stdout, buf, n);
  }

  return 0;
}
