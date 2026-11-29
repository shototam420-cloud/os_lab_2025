#include "net.h"
#include <limits.h>

int main(int argc, char **argv) {
  if (argc != 4) {
    fprintf(stderr, "Использование: %s PORT BUFSIZE BACKLOG\n", argv[0]);
    return 1;
  }
  struct sockaddr_in local = address(NULL, number(argv[1], 65535, "PORT"));
  size_t capacity = number(argv[2], 65536, "BUFSIZE");
  int backlog = (int)number(argv[3], INT_MAX, "BACKLOG");
  char buffer[capacity];
  int listener = socket(AF_INET, SOCK_STREAM, 0);
  if (listener < 0)
    fail("socket");
  int reuse = 1;
  if (setsockopt(listener, SOL_SOCKET, SO_REUSEADDR, &reuse, sizeof(reuse)) < 0)
    fail("SO_REUSEADDR");
  if (bind(listener, (struct sockaddr *)&local, sizeof(local)) < 0)
    fail("bind");
  if (listen(listener, backlog) < 0)
    fail("listen");

  fprintf(stderr, "TCP: ожидаю подключения\n");
  for (;;) {
    // listener принимает подключения, client обслуживает одного клиента.
    int client = accept(listener, NULL, NULL);
    if (client < 0) {
      if (errno == EINTR || errno == ECONNABORTED)
        continue;
      fail("accept");
    }
    fprintf(stderr, "TCP: клиент подключился\n");
    for (;;) {
      ssize_t n = recv(client, buffer, capacity, 0);
      if (n > 0) {
        output(buffer, (size_t)n);
        continue;
      }
      if (n < 0 && errno == EINTR)
        continue;
      if (n < 0)
        perror("recv");
      // EOF или сбой завершает текущий сеанс. Возвращаемся к accept.
      break;
    }
    close(client);
  }
}
