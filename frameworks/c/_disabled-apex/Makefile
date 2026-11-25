CC ?= gcc
CFLAGS ?= -std=gnu11 -O3 -D_GNU_SOURCE -pthread -Wall -Wextra -Iapex/include
LDFLAGS ?= -pthread

all: app

apex/libapex.a:
	$(MAKE) -C apex

app: server.c payload.h apex/libapex.a
	$(CC) $(CFLAGS) -o $@ server.c apex/libapex.a $(LDFLAGS)

clean:
	rm -f app

.PHONY: all clean
