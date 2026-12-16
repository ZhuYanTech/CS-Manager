.PHONY: build package test
APP := dist/CS Manager.app
build:
	@mkdir -p "$(APP)/Contents/MacOS" "$(APP)/Contents/Resources"
	CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -trimpath -o "$(APP)/Contents/MacOS/CS Manager" .
	cp resources/manager-Info.plist "$(APP)/Contents/Info.plist"
	/usr/bin/plutil -replace CFBundleShortVersionString -string "$$(cat VERSION)" "$(APP)/Contents/Info.plist"
	cp resources/icon.png "$(APP)/Contents/Resources/"
	@if [ -d "$(APP)/Contents/Resources/csescape-runtime" ]; then \
		previous=$$(mktemp -d dist/.previous-resources.XXXXXX) && \
		mv "$(APP)/Contents/Resources/csescape-runtime" "$$previous/"; \
	fi
	/usr/bin/codesign --force --sign - "$(APP)"
	/usr/bin/codesign --verify --deep --strict "$(APP)"
package: build
	mkdir -p npm/assets
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o npm/assets/cs-manager-linux-x64 .
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o npm/assets/cs-manager-win32-x64.exe .
	/usr/bin/ditto -c -k --sequesterRsrc --keepParent "$(APP)" npm/assets/CS-Manager-darwin-arm64.zip
test:
	python3 -I -B tests/test_escape_probe.py
	python3 -I -B tests/test_escape_standalone.py
	python3 -I -B tests/test_escape_web.py
	python3 -I -B tests/test_synthetic_gui.py
	node --test tests/local_workspace.test.cjs tests/nonce_autosubmit.test.cjs tests/manager_keys.test.cjs tests/folder_picker.test.cjs
	go test -race ./...
	go vet ./...
