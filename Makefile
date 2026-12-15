VERSION ?= 0.1.0

.PHONY: test install app package

test:
	go test -race ./...
	go vet ./...

install:
	go install .

app:
	VERSION=$(VERSION) ./build.sh

package: app
	./packaging/package.sh
