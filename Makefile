.PHONY: build test vet clean

build:
	mkdir -p bin
	go build -o bin/example ./main

test:
	go test ./...

vet:
	go vet ./...

clean:
	rm -f bin/example
