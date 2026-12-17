.PHONY: build package test
APP := dist/CS Manager.app
build:
	@mkdir -p "$(APP)/Contents/MacOS" "$(APP)/Contents/Resources"
	CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -trimpath -o "$(APP)/Contents/MacOS/CS Manager" .
	cp resources/manager-Info.plist "$(APP)/Contents/Info.plist"
	/usr/bin/plutil -replace CFBundleShortVersionString -string "$$(cat VERSION)" "$(APP)/Contents/Info.plist"
	cp resources/icon.png "$(APP)/Contents/Resources/"
	@if [ "$$(ls -A "$(APP)/Contents/Resources")" != icon.png ]; then \
		echo 'Unexpected files in app Resources. Move the old app aside before rebuilding.' >&2; exit 1; \
	fi
	/usr/bin/codesign --force --sign - "$(APP)"
	/usr/bin/codesign --verify --deep --strict "$(APP)"
package: build
	mkdir -p npm/assets
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o npm/assets/cs-manager-linux-x64 .
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o npm/assets/cs-manager-win32-x64.exe .
	/usr/bin/ditto -c -k --sequesterRsrc --keepParent "$(APP)" npm/assets/CS-Manager-darwin-arm64.zip
test:
	node --test tests/*.test.cjs
	go test -race ./...
	go vet ./...
