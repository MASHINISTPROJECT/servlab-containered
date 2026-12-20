BINARY ?= servlab-containered
VERSION ?= 0.4.2
FRONTEND_DIST ?= frontend/vite-output

.PHONY: build frontend-build embed run clean

build: embed
	CGO_ENABLED=0 go build -tags containers_image_openpgp -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o $(BINARY) ./cmd

frontend-build:
	@node -e 'const a=Number(process.versions.node.split(".")[0]);if(a<20||(a===21)){console.error("Frontend build requires Node.js 20 or 22+ (found "+process.versions.node+")");process.exit(1)}'
	@test -d frontend/node_modules || (cd frontend && npm ci)
	cd frontend && VITE_SERVLAB_VERSION=$(VERSION) npm run build

# Copy Vite's generated static site into the Go embed directory.
embed: frontend-build
	@test -f "$(FRONTEND_DIST)/index.html" || (echo "Vite output not found: $(FRONTEND_DIST)" >&2; exit 1)
	rm -rf web/assets web/_nuxt web/200.html web/404.html web/index.html web/servnix-logo.png
	cp -R "$(FRONTEND_DIST)"/. web/

run: embed
	go run -ldflags="-X main.version=$(VERSION)" ./cmd -db ./servlab.db

clean:
	rm -f $(BINARY)
