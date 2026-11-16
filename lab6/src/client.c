#define _POSIX_C_SOURCE 200809L
#include "common.h"

#include <arpa/inet.h>
#include <ctype.h>
#include <inttypes.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <unistd.h>

enum { MAX_SERVERS = 256 };

typedef struct {
  struct sockaddr_in address;
  char name[INET_ADDRSTRLEN + 8];
  Request request;
  uint64_t result;
  bool ok;
} ServerTask;

static char *trim(char *line) {
  // Убираем пробелы и перевод строки перед разбором адреса.
  while (isspace((unsigned char)*line))
    ++line;
  char *end = line + strlen(line);
  while (end > line && isspace((unsigned char)end[-1]))
    *--end = '\0';
  return line;
}

static bool read_servers(const char *path, ServerTask **tasks, size_t *count) {
  FILE *file = fopen(path, "r");
  if (!file) {
    perror(path);
    return false;
  }
  char *line = NULL;
  size_t capacity = 0;
  *tasks = NULL;
  *count = 0;
  bool valid = true;
  unsigned long line_number = 0;
  // getline расширяет буфер сам, поэтому длина строки не фиксирована.
  while (getline(&line, &capacity, file) != -1) {
    ++line_number;
    char *entry = trim(line);
    if (*entry == '\0' || *entry == '#')
      continue;
    // Каждая непустая строка задаёт ровно один IPv4-адрес и порт.
    char *colon = strchr(entry, ':');
    uint64_t port;
    if (!colon || strchr(colon + 1, ':')) {
      valid = false;
    } else {
      *colon = '\0';
      valid = parse_u64(colon + 1, &port) && port > 0 && port <= 65535;
    }
    if (!valid || *count == MAX_SERVERS) {
      fprintf(stderr, "%s:%lu: неверный адрес или слишком много серверов\n",
              path, line_number);
      valid = false;
      break;
    }
    ServerTask task = {0};
    task.address.sin_family = AF_INET;
    task.address.sin_port = htons((uint16_t)port);
    // inet_pton переводит текстовый IP в адрес для connect.
    if (inet_pton(AF_INET, entry, &task.address.sin_addr) != 1) {
      fprintf(stderr, "%s:%lu: ожидается IPv4-адрес\n", path, line_number);
      valid = false;
      break;
    }
    snprintf(task.name, sizeof(task.name), "%s:%" PRIu64, entry, port);
    ServerTask *grown = realloc(*tasks, (*count + 1) * sizeof(**tasks));
    if (!grown) {
      perror("realloc");
      valid = false;
      break;
    }
    *tasks = grown;
    (*tasks)[(*count)++] = task;
  }
  if (ferror(file)) {
    perror("getline");
    valid = false;
  }
  free(line);
  fclose(file);
  if (*count == 0) {
    fprintf(stderr, "Файл серверов пуст\n");
    valid = false;
  }
  if (!valid) {
    free(*tasks);
    *tasks = NULL;
    *count = 0;
  }
  return valid;
}

static void *contact_server(void *argument) {
  ServerTask *task = argument;
  // У каждого потока свой сокет и свой участок вычисления.
  int fd = socket(AF_INET, SOCK_STREAM, 0);
  if (fd < 0) {
    perror("socket");
    return NULL;
  }
  if (connect(fd, (struct sockaddr *)&task->address, sizeof(task->address)) <
      0) {
    perror(task->name);
  } else if (!send_request(fd, &task->request)) {
    perror("send");
  } else if (receive_result(fd, &task->result) != 1) {
    fprintf(stderr, "%s: ответ не получен полностью\n", task->name);
  } else {
    // Главный поток прочитает результат только после pthread_join.
    task->ok = true;
  }
  close(fd);
  return NULL;
}

int main(int argc, char **argv) {
  uint64_t k = 0;
  uint64_t mod = 0;
  const char *path = NULL;
  bool have_k = false;
  for (int i = 1; i < argc; ++i) {
    if (i + 1 >= argc) {
      fprintf(stderr,
              "Использование: %s --k 1000 --mod 1009 --servers servers.txt\n",
              argv[0]);
      return 1;
    }
    if (strcmp(argv[i], "--k") == 0) {
      have_k = parse_u64(argv[++i], &k);
      if (!have_k) {
        fprintf(stderr, "Некорректное k\n");
        return 1;
      }
    } else if (strcmp(argv[i], "--mod") == 0) {
      if (!parse_u64(argv[++i], &mod) || mod == 0) {
        fprintf(stderr, "mod должен быть положительным\n");
        return 1;
      }
    } else if (strcmp(argv[i], "--servers") == 0) {
      path = argv[++i];
    } else {
      fprintf(stderr, "Неизвестный аргумент: %s\n", argv[i]);
      return 1;
    }
  }
  if (!have_k || mod == 0 || !path) {
    fprintf(stderr,
            "Использование: %s --k 1000 --mod 1009 --servers servers.txt\n",
            argv[0]);
    return 1;
  }

  ServerTask *tasks;
  size_t count;
  if (!read_servers(path, &tasks, &count))
    return 1;
  pthread_t threads[MAX_SERVERS];
  size_t created = 0;
  for (size_t i = 0; i < count; ++i) {
    // i-я часть факториала уйдёт i-му серверу.
    Range range = split_range(1, k, count, i);
    tasks[i].request = (Request){range.begin, range.end, mod};
    // Отдельный поток ждёт свой сервер; соединения работают одновременно.
    int error = pthread_create(&threads[i], NULL, contact_server, &tasks[i]);
    if (error != 0) {
      fprintf(stderr, "Не удалось создать поток для %s\n", tasks[i].name);
      break;
    }
    ++created;
  }

  uint64_t answer = 1 % mod;
  bool success = created == count;
  // join дожидается всех ответов, затем объединяем частичные произведения.
  for (size_t i = 0; i < created; ++i) {
    int error = pthread_join(threads[i], NULL);
    if (error != 0 || !tasks[i].ok) {
      fprintf(stderr, "%s: вычисление не завершилось\n", tasks[i].name);
      success = false;
      continue;
    }
    printf("%s: [%" PRIu64 ", %" PRIu64 "] -> %" PRIu64 "\n", tasks[i].name,
           tasks[i].request.begin, tasks[i].request.end, tasks[i].result);
    answer = multiply_mod(answer, tasks[i].result, mod);
  }
  free(tasks);
  if (!success)
    return 1;
  printf("answer: %" PRIu64 "\n", answer);
  return 0;
}
