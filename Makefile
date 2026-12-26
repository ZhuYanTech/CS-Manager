.PHONY: build package test
APP := dist/CS Manager.app
build:
	@set -eu; \
	dest="$(APP)"; parent=$$(dirname "$$dest"); mkdir -p "$$parent"; \
	stage=$$(mktemp -d "$$parent/.cs-manager-build.XXXXXXXX"); \
	trap 'rm -rf "$$stage"' EXIT; \
	app="$$stage/CS Manager.app"; \
	mkdir -p "$$app/Contents/MacOS" "$$app/Contents/Resources"; \
	CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -trimpath -o "$$app/Contents/MacOS/CS Manager" .; \
	cp resources/manager-Info.plist "$$app/Contents/Info.plist"; \
	version=$$(cat VERSION); \
	/usr/bin/plutil -replace CFBundleShortVersionString -string "$$version" "$$app/Contents/Info.plist"; \
	cp resources/icon.png "$$app/Contents/Resources/"; \
	/usr/bin/codesign --force --sign - "$$app"; \
	/usr/bin/codesign --verify --deep --strict "$$app"; \
	go run ./internal/macpublish "$$app" "$$dest"
package: build
	mkdir -p npm/assets
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o npm/assets/cs-manager-linux-x64 .
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o npm/assets/cs-manager-win32-x64.exe .
	/usr/bin/ditto -c -k --sequesterRsrc --keepParent "$(APP)" npm/assets/CS-Manager-darwin-arm64.zip
test:
	node --test tests/*.test.cjs
	go test -race ./...
	go vet ./...
