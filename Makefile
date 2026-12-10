BINARY := bin/siakad-backend

.PHONY: build run run-local test test-integration fmt vet clean

build:
	@mkdir -p bin
	go build -o $(BINARY) ./cmd/restapi

run:
	go run ./cmd/restapi

run-local:
	SIAKAD_PROFILE=local go run ./cmd/restapi

test:
	go test ./...

# Butuh MySQL lokal (docker/compose.yaml) dan database siakad_test yang sudah dimigrasi:
#   (cd ../siakad-migrations && DB_NAME=siakad_test ./bin/siakad-migrations migrate)
test-integration:
	SIAKAD_INTEGRATION=1 go test -count=1 -p 1 ./internal/integration/...

fmt:
	gofmt -w .

vet:
	go vet ./...

clean:
	rm -rf bin
