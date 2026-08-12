.PHONY: build run clean

build:
	go build -o bin/server ./cmd/server

run: build
	./bin/server --port 8080 --static ./public --debug

clean:
	rm -rf bin/
