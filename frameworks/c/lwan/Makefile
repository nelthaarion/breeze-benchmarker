CC = cc
CFLAGS = -std=gnu11 -O3 -Wall -Wextra -pthread -include lwan/build/lwan-build-config.h -Ilwan/src/lib
LDLIBS = -Wl,-whole-archive lwan/build/src/lib/liblwan.a -Wl,-no-whole-archive -pthread -lz -lm

all: app

lwan/build/src/lib/liblwan.a:
	cmake -S lwan -B lwan/build -DCMAKE_BUILD_TYPE=Release -DMTUNE_NATIVE=OFF
	$(MAKE) -C lwan/build lwan-static

app: server.c payload.h lwan/build/src/lib/liblwan.a
	$(CC) $(CFLAGS) -o $@ server.c $(LDLIBS)

clean:
	$(RM) app

.PHONY: all clean
