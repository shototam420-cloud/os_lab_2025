#define _POSIX_C_SOURCE 200809L
#include "common.h"

#include <errno.h>
#include <inttypes.h>
#include <netinet/in.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <unistd.h>

enum { MAX_THREADS = 256 };

typedef struct {
  Range range;
  uint64_t mod;
  uint64_t result;
} Worker;

static void *calculate(void *argument) {
  Worker *worker = argument;
  // Результат остаётся в структуре потока, переданной из handle_client.
  worker->result = range_product(worker->range, worker->mod);
  return NULL;
}

static void handle_client(int fd, unsigned int thread_count) {
  Request request;
  // Запрос содержит begin, end и mod; receive_request дочитывает все 24 байта.
  int status = receive_request(fd, &request);
  if (status != 1) {
    if (status < 0)
      fprintf(stderr, "Неполный запрос или ошибка чтения\n");
    return;
  }
  if (request.mod == 0 || request.begin == 0) {
    fprintf(stderr, "Некорректный модуль или начало диапазона\n");
    return;
  }

  pthread_t threads[MAX_THREADS];
  Worker workers[MAX_THREADS];
  unsigned int created = 0;
  for (unsigned int i = 0; i < thread_count; ++i) {
    // Делим полученный от клиента отрезок без пропусков и пересечений.
    workers[i].range =
        split_range(request.begin, request.end, thread_count, i);
    workers[i].mod = request.mod;
    // Каждый поток записывает только свой result: мьютекс не требуется.
    int error = pthread_create(&threads[i], NULL, calculate, &workers[i]);
    if (error != 0) {
      fprintf(stderr, "pthread_create: %s\n", strerror(error));
      break;
    }
    ++created;
  }

  uint64_t total = 1 % request.mod;
  // Умножаем результаты только после завершения соответствующих потоков.
  for (unsigned int i = 0; i < created; ++i) {
    int error = pthread_join(threads[i], NULL);
    if (error != 0) {
      fprintf(stderr, "pthread_join: %s\n", strerror(error));
      return;
    }
    total = multiply_mod(total, workers[i].result, request.mod);
  }
  if (created != thread_count)
    return;

  printf("[%" PRIu64 ", %" PRIu64 "] mod %" PRIu64 " = %" PRIu64 "\n",
         request.begin, request.end, request.mod, total);
  if (!send_result(fd, total))
    perror("send");
}

int main(int argc, char **argv) {
  uint64_t port = 0;
  uint64_t threads = 0;
  for (int i = 1; i < argc; ++i) {
    if (i + 1 >= argc) {
      fprintf(stderr, "Использование: %s --port 20001 --tnum 4\n", argv[0]);
      return 1;
    }
    if (strcmp(argv[i], "--port") == 0) {
      if (!parse_u64(argv[++i], &port) || port == 0 || port > 65535) {
        fprintf(stderr, "Порт должен быть от 1 до 65535\n");
        return 1;
      }
    } else if (strcmp(argv[i], "--tnum") == 0) {
      if (!parse_u64(argv[++i], &threads) || threads == 0 ||
          threads > MAX_THREADS) {
        fprintf(stderr, "Число потоков должно быть от 1 до %d\n", MAX_THREADS);
        return 1;
      }
    } else {
      fprintf(stderr, "Неизвестный аргумент: %s\n", argv[i]);
      return 1;
    }
  }
  if (port == 0 || threads == 0) {
    fprintf(stderr, "Использование: %s --port 20001 --tnum 4\n", argv[0]);
    return 1;
  }

  int listener = socket(AF_INET, SOCK_STREAM, 0);
  if (listener < 0) {
    perror("socket");
    return 1;
  }
  int reuse = 1;
  // Разрешаем быстро занять тот же порт после перезапуска сервера.
  if (setsockopt(listener, SOL_SOCKET, SO_REUSEADDR, &reuse, sizeof(reuse)) < 0)
    perror("setsockopt");
  struct sockaddr_in address = {0};
  address.sin_family = AF_INET;
  // INADDR_ANY принимает подключения через любой локальный IPv4-интерфейс.
  address.sin_addr.s_addr = htonl(INADDR_ANY);
  address.sin_port = htons((uint16_t)port);
  if (bind(listener, (struct sockaddr *)&address, sizeof(address)) < 0 ||
      listen(listener, 128) < 0) {
    perror("bind/listen");
    close(listener);
    return 1;
  }
  printf("Сервер слушает порт %" PRIu64 "\n", port);
  fflush(stdout);

  for (;;) {
    // accept даёт новый сокет клиента; listener остаётся для следующих.
    int client = accept(listener, NULL, NULL);
    if (client < 0) {
      if (errno != EINTR)
        perror("accept");
      continue;
    }
    handle_client(client, (unsigned int)threads);
    close(client);
  }
}
