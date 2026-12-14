BINARY := bin/drifter

.PHONY: build test install clean

build:
	go build -o $(BINARY) ./cmd/drifter

test:
	go test -v ./...

install:
	go install ./cmd/drifter

clean:
	rm -rf bin
