#include "net.h"

int main(int argc, char **argv) {
  if (argc != 4) {
    fprintf(stderr, "Использование: %s IP PORT BUFSIZE\n", argv[0]);
    return 1;
  }
  struct sockaddr_in server = address(argv[1], number(argv[2], 65535, "PORT"));
  size_t capacity = number(argv[3], 65536, "BUFSIZE");
  char buffer[capacity];
  int fd = socket(AF_INET, SOCK_STREAM, 0);
  if (fd < 0)
    fail("socket");
  if (connect(fd, (struct sockaddr *)&server, sizeof(server)) < 0)
    fail("connect");

  ssize_t n;
  while ((n = read(STDIN_FILENO, buffer, capacity)) != 0) {
    if (n < 0) {
      if (errno == EINTR)
        continue;
      fail("stdin");
    }
    // TCP может принять только часть буфера. Досылаем остаток.
    size_t sent = 0;
    while (sent < (size_t)n) {
      ssize_t part = send(fd, buffer + sent, (size_t)n - sent, MSG_NOSIGNAL);
      if (part < 0 && errno == EINTR)
        continue;
      if (part < 0)
        fail("send");
      if (part == 0)
        return 1;
      sent += (size_t)part;
    }
  }
  close(fd);
  return 0;
}
