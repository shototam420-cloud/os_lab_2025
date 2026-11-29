CC ?= cc
CFLAGS ?= -std=c11 -O2 -Wall -Wextra -Wpedantic

PROGRAMS = tcpclient tcpserver udpclient udpserver

all: $(PROGRAMS)

$(PROGRAMS): %: src/%.c src/net.h
	$(CC) $(CPPFLAGS) $(CFLAGS) $< $(LDFLAGS) $(LDLIBS) -o $@

clean:
	rm -f $(PROGRAMS)

.PHONY: all clean
