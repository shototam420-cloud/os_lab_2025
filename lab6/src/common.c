#include "common.h"

#include <errno.h>
#include <limits.h>
#include <stddef.h>
#include <stdlib.h>
#include <sys/socket.h>

bool parse_u64(const char *text, uint64_t *value) {
  if (!text || !*text || !value)
    return false;
  // Не допускаем знак, пробелы и символы после числа.
  for (const char *p = text; *p; ++p)
    if (*p < '0' || *p > '9')
      return false;
  errno = 0;
  unsigned long long parsed = strtoull(text, NULL, 10);
  if (errno == ERANGE)
    return false;
#if ULLONG_MAX > UINT64_MAX
  if (parsed > UINT64_MAX)
    return false;
#endif
  *value = (uint64_t)parsed;
  return true;
}

Range split_range(uint64_t begin, uint64_t end, uint64_t parts, uint64_t index) {
  // begin > end обозначает пустую часть; её произведение равно 1 mod m.
  Range empty = {1, 0};
  if (parts == 0 || index >= parts || begin > end)
    return empty;

  uint64_t length = end - begin + 1;
  uint64_t base = length / parts;
  uint64_t extra = length % parts;
  uint64_t size = base + (index < extra);
  if (size == 0)
    return empty;

  // Первые extra частей получают по одному дополнительному числу.
  uint64_t offset = index * base + (index < extra ? index : extra);
  Range result = {begin + offset, begin + offset + (size - 1)};
  return result;
}

static uint64_t add_mod(uint64_t a, uint64_t b, uint64_t mod) {
  // a и b меньше mod; проверка через вычитание исключает переполнение uint64_t.
  return a >= mod - b ? a - (mod - b) : a + b;
}

uint64_t multiply_mod(uint64_t a, uint64_t b, uint64_t mod) {
  uint64_t result = 0;
  a %= mod;
  // Каждый бит b задаёт, нужно ли добавить текущую степень двойки.
  while (b != 0) {
    if (b & 1)
      result = add_mod(result, a, mod);
    b >>= 1;
    if (b != 0)
      a = add_mod(a, a, mod);
  }
  return result;
}

uint64_t range_product(Range range, uint64_t mod) {
  uint64_t result = 1 % mod; // Пустой диапазон даёт нейтральный элемент.
  if (range.begin > range.end)
    return result;
  for (uint64_t n = range.begin;; ++n) {
    result = multiply_mod(result, n, mod);
    // Если остаток стал нулём, дальнейшие множители его не изменят.
    if (n == range.end || result == 0)
      break;
  }
  return result;
}

static void encode_u64(unsigned char *bytes, uint64_t value) {
  // Фиксируем порядок байтов независимо от архитектуры клиента и сервера.
  for (int i = 7; i >= 0; --i) {
    bytes[i] = (unsigned char)value;
    value >>= 8;
  }
}

static uint64_t decode_u64(const unsigned char *bytes) {
  uint64_t value = 0;
  for (int i = 0; i < 8; ++i)
    value = (value << 8) | bytes[i];
  return value;
}

static bool write_exact(int fd, const unsigned char *bytes, size_t length) {
  size_t sent = 0;
  // send может принять лишь часть буфера; продолжаем с первого неотправленного байта.
  while (sent < length) {
    ssize_t n = send(fd, bytes + sent, length - sent, MSG_NOSIGNAL);
    if (n < 0 && errno == EINTR)
      continue;
    if (n <= 0)
      return false;
    sent += (size_t)n;
  }
  return true;
}

static int read_exact(int fd, unsigned char *bytes, size_t length) {
  // TCP передаёт поток: один recv может вернуть лишь часть сообщения.
  size_t received = 0;
  while (received < length) {
    ssize_t n = recv(fd, bytes + received, length - received, 0);
    if (n < 0 && errno == EINTR)
      continue;
    if (n < 0 || (n == 0 && received != 0))
      return -1;
    if (n == 0)
      return 0;
    received += (size_t)n;
  }
  return 1;
}

bool send_request(int fd, const Request *request) {
  // Фиксированный формат: три числа по 8 байт в сетевом порядке.
  unsigned char bytes[24];
  encode_u64(bytes, request->begin);
  encode_u64(bytes + 8, request->end);
  encode_u64(bytes + 16, request->mod);
  return write_exact(fd, bytes, sizeof(bytes));
}

int receive_request(int fd, Request *request) {
  unsigned char bytes[24];
  int status = read_exact(fd, bytes, sizeof(bytes));
  if (status == 1) {
    request->begin = decode_u64(bytes);
    request->end = decode_u64(bytes + 8);
    request->mod = decode_u64(bytes + 16);
  }
  return status;
}

bool send_result(int fd, uint64_t result) {
  unsigned char bytes[8];
  encode_u64(bytes, result);
  return write_exact(fd, bytes, sizeof(bytes));
}

int receive_result(int fd, uint64_t *result) {
  unsigned char bytes[8];
  int status = read_exact(fd, bytes, sizeof(bytes));
  if (status == 1)
    *result = decode_u64(bytes);
  return status;
}
