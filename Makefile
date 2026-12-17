.PHONY: test test-installer test-identity package-installer test-mcp mcp-image test-mcp-image test-desktop test-integration vet vet-desktop build build-desktop app release-local complexity staticcheck quality bench-performance bench-compile bench-compare bench-summary

test:
	go test ./...

test-desktop:
	node --test internal/desktop/app.test.mjs internal/delegation/panel.test.mjs

test-installer:
	python3 scripts/install_opcode_test.py
	python3 scripts/server_admin_test.py
	sh -n deploy/mcp/renew.sh

test-identity:
	python3 scripts/identity_smoke.py

INSTALL_ARCH ?= amd64
INSTALL_NAME := opcode-server-linux-$(INSTALL_ARCH)
package-installer:
	CGO_ENABLED=0 GOOS=linux GOARCH=$(INSTALL_ARCH) go build -trimpath -o bin/$(INSTALL_NAME) .
	tar -czf bin/$(INSTALL_NAME).tar.gz --transform='s,^,opcode-server/,' \
		bin/$(INSTALL_NAME) scripts/install_opcode.py scripts/opcode_identity.py \
		deploy/mcp/https.conf.in deploy/mcp/identity.yaml deploy/mcp/ollama.service \
		deploy/mcp/opcode-*.service deploy/mcp/opcode-*.timer deploy/mcp/renew.sh examples/mcp-agent.json examples/mcp-agent-nvidia.json \
		examples/mcp-remote.json examples/mcp-planner.md docs/installation-server.md \
		docs/mcp-clients.md docs/mcp-server.md docs/local-plugin.md docs/operations.md docs/plugin-reliability.md docs/local-release.md docs/migration.md cmd/plugin/SKILL.md
	cd bin && sha256sum $(INSTALL_NAME).tar.gz > $(INSTALL_NAME).tar.gz.sha256

test-mcp: build
	timeout 90s python3 scripts/mcp-smoke.py ./bin/opcode

MCP_IMAGE ?= opcode-mcp:local
MCP_BUILD_DIR ?= bin
MCP_SECCOMP := $(MCP_BUILD_DIR)/opcode-mcp-seccomp.json

mcp-image:
	python3 scripts/mcp_seccomp.py "$(MCP_SECCOMP)"
	CGO_ENABLED=0 GOOS=linux go build -tags opcode_mcp_container -trimpath -o "$(MCP_BUILD_DIR)/opcode-mcp" .
	docker build -f deploy/mcp/Dockerfile -t "$(MCP_IMAGE)" "$(MCP_BUILD_DIR)"

test-mcp-image: mcp-image
	CGO_ENABLED=0 GOOS=linux go test -c -tags opcode_mcp_container -trimpath -o "$(MCP_BUILD_DIR)/shell.test" ./internal/llm/tools/shell
	sh scripts/test-mcp-image.sh "$(MCP_IMAGE)" "$(MCP_SECCOMP)" "$(abspath $(MCP_BUILD_DIR)/shell.test)"

test-integration:
	OPCODE_LIVE_TESTS= OPCODE_LIVE_OLLAMA= go test -race -p 1 -tags integration ./...

vet:
	go vet ./...
	go vet -tags integration ./...

complexity:
	gocognit -over 30 cmd internal scripts main.go

staticcheck:
	staticcheck ./...
	staticcheck -tags integration ./...

quality: complexity staticcheck vet test test-desktop test-installer test-adapter test-integration

# Identical offline fixtures/toolchain are required for paired comparisons.
BENCH_PACKAGES := ./internal/llm/tools ./internal/llm/agent ./internal/llm/provider ./internal/message ./internal/desktop
BENCH_PATTERN := Benchmark(WorkspaceDigest|WarmCodeIndexSearch|FullWarmCodeIndexSearch|CitationCurrent|IndexRefreshChanges|ContextPreparation|PreparedImageBudget|AuditKnownTokenizer|ConversationProjection|AuditReload|AuditReads|AuditReviewCost)

bench-compile:
	OPCODE_LIVE_TESTS= OPCODE_LIVE_OLLAMA= go test -p 1 -run '^$$' $(BENCH_PACKAGES)

bench-performance:
	OPCODE_LIVE_TESTS= OPCODE_LIVE_OLLAMA= go test -p 1 -run '^$$' -bench '$(BENCH_PATTERN)' -benchmem -benchtime=100x -count=3 $(BENCH_PACKAGES)

bench-summary:
	GOMAXPROCS=2 go test -p 1 -run '^$$' -bench '^BenchmarkAuxiliaryHistoryBudget$$' -benchmem -benchtime=3x -count=3 ./internal/llm/agent

bench-compare:
	go run ./scripts/bench-compare -before '$(BEFORE)' -after '$(AFTER)'

build:
	go build -trimpath -o bin/opcode .

# The native app window (Wails). Linux needs GTK 3 and WebKitGTK 4.1:
#   sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev
# With WebKitGTK 4.0 drop webkit2_41; on macOS and Windows use DESKTOP_TAGS=desktop,production.
DESKTOP_TAGS ?= desktop,production,webkit2_41

build-desktop:
	go build -trimpath -tags '$(DESKTOP_TAGS)' -o bin/opcode-desktop .

vet-desktop:
	go vet -tags '$(DESKTOP_TAGS)' ./cmd/...

# Opens the app in its native window, on the current workspace.
app: build-desktop
	./bin/opcode-desktop app

# Archives/checksums only; no tags, pushes or publication.
VERSION ?= dev
TARGETS ?= linux/amd64,linux/arm64,darwin/amd64,darwin/arm64,windows/amd64,windows/arm64
release-local:
	go run ./scripts/build-release -version '$(VERSION)' -targets '$(TARGETS)'

.PHONY: test-plugin-eval test-plugin-replay test-adapter test-codaro
test-plugin-replay: build
	timeout 300s python3 scripts/plugin_eval.py --replay --binary ./bin/opcode

test-adapter:
	python3 scripts/evaluation_adapter_test.py -v

# Run in the Python environment that provides the Codaro Agent API.
test-codaro:
	python3 -c 'import codaro.llm.factory'
	python3 scripts/evaluation_adapter_test.py -v -k codaro

test-plugin-eval: test-adapter
	python3 scripts/plugin_test.py
	python3 scripts/plugin_eval.py
