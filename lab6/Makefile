CC ?= cc
CFLAGS ?= -std=c11 -O2 -Wall -Wextra -Wpedantic
LDLIBS = -pthread

all: client server

common.o: src/common.c src/common.h
	$(CC) $(CFLAGS) -c src/common.c -o $@

libfactorial.a: common.o
	ar rcs $@ $<

client: src/client.c src/common.h libfactorial.a
	$(CC) $(CFLAGS) -pthread src/client.c libfactorial.a -o $@ $(LDLIBS)

server: src/server.c src/common.h libfactorial.a
	$(CC) $(CFLAGS) -pthread src/server.c libfactorial.a -o $@ $(LDLIBS)

clean:
	rm -f client server common.o libfactorial.a

.PHONY: all clean
