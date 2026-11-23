CXX ?= g++
CXXFLAGS ?= -std=c++20 -O3 -pthread -IuWebSockets/src -IuWebSockets/uSockets/src

all: app

uWebSockets/uSockets/uSockets.a:
	$(MAKE) -C uWebSockets/uSockets

app: main.cpp payload.h uWebSockets/uSockets/uSockets.a
	$(CXX) $(CXXFLAGS) -o $@ main.cpp uWebSockets/uSockets/uSockets.a -lz

clean:
	rm -f app

.PHONY: all clean
