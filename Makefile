# make build | test | frontend | frontend-test | release | clean
GO ?= go
VERSION ?= $(shell git describe --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test vet clean frontend frontend-test release

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/workbench ./cmd/workbench

vet:
	@unformatted=`gofmt -l cmd internal`; if [ -n "$$unformatted" ]; then echo "gofmt needed: $$unformatted"; exit 1; fi
	$(GO) vet ./...

test: vet
	$(GO) test ./...

# the web page: built into internal/webui/dist, embedded by the next `make build`
frontend:
	cd frontend && npm ci && npm run build

frontend-test:
	cd frontend && npm test && npm run i18n:check

# dist/: tela-workbench-<version>-linux-amd64.tar.gz and -windows-amd64.zip, each the program (page embedded)
# plus the docs, and SHA256SUMS (the in-app update checks against it); run make frontend first. The program
# keeps its data in ~/TelaWorkbench wherever it is unpacked (see config.DefaultRoot).
DOCS := README.md guide.md local.env.example LICENSE requirements-upscale.txt
release:
	@test -f internal/webui/dist/index.html || { echo "the page is not built: make frontend first"; exit 1; }
	rm -rf dist && mkdir -p dist/linux/tela-workbench dist/windows/tela-workbench
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/linux/tela-workbench/workbench ./cmd/workbench
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/windows/tela-workbench/workbench.exe ./cmd/workbench
	for os in linux windows; do cp $(DOCS) dist/$$os/tela-workbench/ && \
		sed -i "s#](docs/#](https://github.com/moyuwangzi/tela-workbench/blob/main/docs/#g" dist/$$os/tela-workbench/README.md && \
		GO=$(GO) GOOS=$$os GOARCH=amd64 scripts/third-party-licenses.sh > dist/$$os/tela-workbench/THIRD_PARTY_LICENSES.txt || exit 1; done
	tar -C dist/linux -czf dist/tela-workbench-$(VERSION)-linux-amd64.tar.gz tela-workbench
	cd dist/windows && python3 -m zipfile -c ../tela-workbench-$(VERSION)-windows-amd64.zip tela-workbench
	rm -rf dist/linux dist/windows
	cd dist && sha256sum *.tar.gz *.zip > SHA256SUMS

clean:
	rm -rf bin dist
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -delete
