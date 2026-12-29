.PHONY: run build test test-race coverage fmt fmt-check tidy-check vet lint check-go check docker-build docker-test clean
.PHONY: scan-secrets

IMAGE ?= inference-gateway:dev
GITLEAKS_IMAGE := ghcr.io/gitleaks/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f

build:
	go build -o bin/gateway ./cmd/gateway

run:
	go run ./cmd/gateway

test:
	go test ./...

test-race:
	go test -race ./...

coverage:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

fmt:
	gofmt -w cmd internal

fmt-check:
	@files=$$(gofmt -l cmd internal) || exit 1; \
	if [ -n "$$files" ]; then echo "$$files"; echo "Run make fmt"; exit 1; fi

tidy-check:
	go mod tidy -diff

vet:
	go vet ./...

lint:
	golangci-lint run ./...

check-go: fmt-check tidy-check vet test-race build

check: check-go lint

scan-secrets:
	docker run --rm --network none -v "$(CURDIR):/repo:ro" -w /repo \
		$(GITLEAKS_IMAGE) git --redact --verbose --log-opts="--full-history -m HEAD" .

docker-build:
	docker build -t $(IMAGE) .

docker-test: docker-build
	sh scripts/test-container.sh $(IMAGE)

clean:
	rm -f bin/gateway coverage.out
