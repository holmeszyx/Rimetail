APP := rimetail
BUILD_DIR := bin
GO := go

ifeq ($(OS),Windows_NT)
	BIN := $(BUILD_DIR)/$(APP).exe
else
	BIN := $(BUILD_DIR)/$(APP)
endif

.PHONY: all build run vet test fmt tidy clean

all: build

build:
	$(GO) build -o $(BIN) .

run:
	$(GO) run .

vet:
	$(GO) vet ./...

test: vet
	$(GO) test -v ./...

fmt:
	gofmt -w .

tidy:
	$(GO) mod tidy

clean:
	rm -rf $(BUILD_DIR)
