APP := openstack-image-builder
DIST := dist
GOOS ?= linux
GOARCH ?= amd64

.PHONY: all frontend backend test clean run-dry

all: frontend backend

frontend:
	cd web && npm install && npm run build
	rm -rf internal/webui/dist
	mkdir -p internal/webui/dist
	cp -a web/dist/. internal/webui/dist/

backend:
	mkdir -p $(DIST)
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) go build -o $(DIST)/$(APP) ./cmd/openstack-image-builder

test:
	go test ./...
	cd web && npm install && npm run build

clean:
	rm -rf $(DIST) web/dist web/node_modules

run-dry: all
	./$(DIST)/$(APP) --dry-run --listen 127.0.0.1:8080 --workdir ./data
