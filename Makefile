.PHONY: desktop

desktop_bundle := $(CURDIR)/tmp/desktop/Legos.app/Contents
CGO_CFLAGS ?= -O2 -g

frontend/node_modules/.package-lock.json: frontend/package.json frontend/package-lock.json
	npm --prefix frontend ci

desktop: frontend/node_modules/.package-lock.json
	npm --prefix frontend run build
	mkdir -p backend/internal/http/dist "$(desktop_bundle)/MacOS"
	rsync -a --delete frontend/dist/ backend/internal/http/dist/
	cd backend/cmd/legos && CGO_ENABLED=1 CGO_CFLAGS="$(CGO_CFLAGS) -mmacosx-version-min=13.0" go build -tags embedstatic,production -ldflags '-extldflags=-mmacosx-version-min=13.0' -o "$(desktop_bundle)/MacOS/legos" .
	cp backend/cmd/legos/Info.plist "$(desktop_bundle)/Info.plist"
	mkdir -p "$(desktop_bundle)/Resources"
	cp backend/cmd/legos/Legos.icns "$(desktop_bundle)/Resources/Legos.icns"
	touch "$(desktop_bundle)/.."
