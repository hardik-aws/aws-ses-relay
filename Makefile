OUT := out
BINARY := $(OUT)/aws-ses-relay
PKG := ./...

.PHONY: all build test vet lint vuln cover clean docker docker-multi run tidy

all: build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) .

test:
	go test -race $(PKG)

vet:
	go vet $(PKG)

# Requires staticcheck: go install honnef.co/go/tools/cmd/staticcheck@latest
lint:
	staticcheck $(PKG)

# Requires govulncheck: go install golang.org/x/vuln/cmd/govulncheck@latest
vuln:
	govulncheck $(PKG)

cover:
	go test -coverprofile=coverage.txt $(PKG)
	go tool cover -func=coverage.txt

tidy:
	go mod tidy

docker:
	docker build -t $(BINARY) .

docker-multi:
	docker buildx build --platform linux/amd64,linux/arm64 -t $(BINARY) .

# Run locally against SES. Requires AWS_REGION and IAM credentials in the env.
run: build
	./$(BINARY) -a :1025

clean:
	rm -rf $(OUT) coverage.txt
