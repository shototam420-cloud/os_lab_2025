#include "net.h"

int main(int argc, char **argv) {
  if (argc != 3) {
    fprintf(stderr, "Использование: %s PORT BUFSIZE\n", argv[0]);
    return 1;
  }
  struct sockaddr_in local = address(NULL, number(argv[1], 65535, "PORT"));
  size_t capacity = number(argv[2], 65507, "BUFSIZE");
  char buffer[capacity];
  int fd = socket(AF_INET, SOCK_DGRAM, 0);
  if (fd < 0)
    fail("socket");
  if (bind(fd, (struct sockaddr *)&local, sizeof(local)) < 0)
    fail("bind");

  fprintf(stderr, "UDP: ожидаю датаграммы\n");
  for (;;) {
    struct sockaddr_in peer;
    socklen_t peer_len = sizeof(peer);
    // recvfrom даёт и данные, и адрес, куда отправить эхо.
    ssize_t n = recvfrom(fd, buffer, capacity, MSG_TRUNC,
                         (struct sockaddr *)&peer, &peer_len);
    if (n < 0) {
      if (errno != EINTR)
        perror("recvfrom");
      continue;
    }
    // В Linux MSG_TRUNC сообщает исходный размер датаграммы.
    if ((size_t)n > capacity) {
      fprintf(stderr, "UDP: датаграмма больше буфера, пропускаю\n");
      continue;
    }
    fprintf(stderr, "UDP: принято %zd байт\n", n);
    if (sendto(fd, buffer, (size_t)n, 0, (struct sockaddr *)&peer, peer_len) < 0)
      perror("sendto");
  }
}
