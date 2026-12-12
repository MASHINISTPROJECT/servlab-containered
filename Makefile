BINARY ?= servlab-containered
VERSION ?= 0.2.0
NUXT_DIR ?= frontend/.output/public

.PHONY: build frontend-build embed run clean

build: embed
	CGO_ENABLED=0 go build -tags containers_image_openpgp -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o $(BINARY) ./cmd

frontend-build:
	@node -e 'const [a,b,c]=process.versions.node.split(".").map(Number);if(a<22||(a===22&&(b<22||(b===22&&c<3)))){console.error("Nuxt 4.7.1 requires Node.js >=22.22.3 (found "+process.versions.node+")");process.exit(1)}'
	@test -d frontend/node_modules || (cd frontend && npm ci)
	cd frontend && NUXT_PUBLIC_SERVLAB_VERSION=$(VERSION) npm run generate

# Copy Nuxt's generated static site into the Go embed directory.
embed: frontend-build
	@test -f "$(NUXT_DIR)/index.html" || (echo "Nuxt output not found: $(NUXT_DIR)" >&2; exit 1)
	rm -rf web/_nuxt web/200.html web/404.html web/index.html web/servnix-logo.png
	cp -R "$(NUXT_DIR)"/. web/

run: embed
	go run -ldflags="-X main.version=$(VERSION)" ./cmd -db ./servlab.db

clean:
	rm -f $(BINARY)
