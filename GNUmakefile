TEST_SERVER_DIR ?= $(CURDIR)/.cronice-test

build:
	go build -v ./...

lint:
	golangci-lint run

generate:
	cd tools && go generate -tags generate ./...

# Acceptance tests against a disposable Cronice server (scripts/cronice-test-server.sh), stopped afterwards.
testacc:
	rm -rf "$(TEST_SERVER_DIR)"
	scripts/cronice-test-server.sh start "$(TEST_SERVER_DIR)" > "$(TEST_SERVER_DIR).env"
	. "$(TEST_SERVER_DIR).env" && TF_ACC=1 go test -v -count=1 -timeout 15m ./...; \
		status=$$?; scripts/cronice-test-server.sh stop "$(TEST_SERVER_DIR)"; rm -f "$(TEST_SERVER_DIR).env"; exit $$status

.PHONY: build lint generate testacc
