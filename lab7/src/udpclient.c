#include "net.h"
#include <sys/time.h>

int main(int argc, char **argv) {
  if (argc != 5) {
    fprintf(stderr, "Использование: %s IP PORT BUFSIZE TIMEOUT_SEC\n", argv[0]);
    return 1;
  }
  struct sockaddr_in server = address(argv[1], number(argv[2], 65535, "PORT"));
  size_t capacity = number(argv[3], 65507, "BUFSIZE");
  struct timeval timeout = {.tv_sec = number(argv[4], 3600, "TIMEOUT_SEC")};
  char buffer[capacity];
  int fd = socket(AF_INET, SOCK_DGRAM, 0);
  if (fd < 0)
    fail("socket");
  if (setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof(timeout)) < 0)
    fail("SO_RCVTIMEO");

  // Для UDP connect только задаёт адресата и фильтрует входящие ответы.
  if (connect(fd, (struct sockaddr *)&server, sizeof(server)) < 0)
    fail("connect UDP");

  ssize_t n;
  while ((n = read(STDIN_FILENO, buffer, capacity)) != 0) {
    if (n < 0) {
      if (errno == EINTR)
        continue;
      fail("stdin");
    }
    // Один вызов send передаёт одну датаграмму.
    if (send(fd, buffer, (size_t)n, 0) < 0)
      fail("send");
    ssize_t reply = recv(fd, buffer, capacity, MSG_TRUNC);
    if (reply < 0) {
      if (errno == EAGAIN || errno == EWOULDBLOCK)
        fprintf(stderr, "UDP: время ожидания ответа истекло\n");
      else
        perror("recv UDP");
      close(fd);
      return 1;
    }
    if (reply != n) {
      fprintf(stderr, "UDP: неверный размер ответа\n");
      close(fd);
      return 1;
    }
    output(buffer, (size_t)reply);
  }
  close(fd);
  return 0;
}
