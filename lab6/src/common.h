#ifndef LAB6_COMMON_H
#define LAB6_COMMON_H

#include <stdbool.h>
#include <stdint.h>

typedef struct {
  uint64_t begin;
  uint64_t end;
} Range;

typedef struct {
  uint64_t begin;
  uint64_t end;
  uint64_t mod;
} Request;

bool parse_u64(const char *text, uint64_t *value);
Range split_range(uint64_t begin, uint64_t end, uint64_t parts, uint64_t index);
uint64_t multiply_mod(uint64_t a, uint64_t b, uint64_t mod);
uint64_t range_product(Range range, uint64_t mod);

// Возвращает 1 при полном чтении, 0 при EOF до первого байта, -1 при ошибке.
int receive_request(int fd, Request *request);
int receive_result(int fd, uint64_t *result);
bool send_request(int fd, const Request *request);
bool send_result(int fd, uint64_t result);

#endif
