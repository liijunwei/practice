#include <stdlib.h>

int numcmp(const void *s1, const void *s2) {
  double v1;
  double v2;

  v1 = atof((const char *)s1);
  v2 = atof((const char *)s2);

  if (v1 < v2) {
    return -1;
  } else if (v1 > v2) {
    return 1;
  } else {
    return 0;
  }
}
