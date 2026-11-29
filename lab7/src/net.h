#ifndef LAB7_NET_H
#define LAB7_NET_H

#include <arpa/inet.h>
#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/socket.h>
#include <unistd.h>

static inline unsigned number(const char *s, unsigned max, const char *name) {
  char *end;
  errno = 0;
  unsigned long n = strtoul(s, &end, 10);
  if (*s < '0' || *s > '9' || *end || errno || !n || n > max) {
    fprintf(stderr, "%s: ожидается число от 1 до %u\n", name, max);
    exit(EXIT_FAILURE);
  }
  return (unsigned)n;
}

static inline void fail(const char *action) {
  perror(action);
  exit(EXIT_FAILURE);
}

static inline struct sockaddr_in address(const char *ip, unsigned port) {
  struct sockaddr_in addr = {0};
  addr.sin_family = AF_INET;
  addr.sin_port = htons((uint16_t)port);
  if (ip == NULL) {
    addr.sin_addr.s_addr = htonl(INADDR_ANY);
  } else if (inet_pton(AF_INET, ip, &addr.sin_addr) != 1) {
    fprintf(stderr, "Неверный IPv4-адрес: %s\n", ip);
    exit(EXIT_FAILURE);
  }
  return addr;
}

static inline void output(const void *buf, size_t len) {
  if (fwrite(buf, 1, len, stdout) != len || fflush(stdout) == EOF)
    fail("stdout");
}
#endif
