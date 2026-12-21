BINARY ?= servlab-containered
VERSION ?= 0.5.0

.PHONY: build embed run clean

build: embed
	CGO_ENABLED=0 go build -tags containers_image_openpgp -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o $(BINARY) ./cmd

# Copy the dependency-free static frontend into the Go embed directory.
embed:
	@test -f frontend/index.html -a -f frontend/app.js -a -f frontend/main.css -a -f frontend/trail.css || (echo "Static frontend source is incomplete" >&2; exit 1)
	rm -rf web/assets web/_nuxt web/index.html web/app.js web/i18n.js web/main.css web/trail.css web/servnix-logo.png web/200.html web/404.html
	cp frontend/index.html frontend/app.js frontend/i18n.js frontend/main.css frontend/trail.css frontend/public/servnix-logo.png web/

run: embed
	go run -ldflags="-X main.version=$(VERSION)" ./cmd -db ./servlab.db

clean:
	rm -f $(BINARY)
