# Makefile for claude-multi-session

BINARY   := cms
PKG      := github.com/dxinli/claude-multi-session
OUTPUT   := bin

.PHONY: all build install test vet fmt clean

all: build

## 构建到 ./$(OUTPUT)/$(BINARY)
build:
	@mkdir -p $(OUTPUT)
	go build -o $(OUTPUT)/$(BINARY) ./cmd/$(BINARY)

## 安装到 $GOPATH/bin / $GOBIN
install:
	go install ./cmd/$(BINARY)

## 运行所有测试
test:
	go test ./...

## go vet
vet:
	go vet ./...

## go fmt
fmt:
	gofmt -s -w .

## 清理构建产物
clean:
	rm -rf $(OUTPUT)
