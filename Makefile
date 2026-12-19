# Yard Makefile
#
# `make check` is what must pass before any commit (see AGENTS.md). The recipes live in scripts/ so they also run
# without make (Git Bash on Windows: ./scripts/check.sh, ./scripts/dev.sh, ./scripts/vm.sh).

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
GOARCH ?= amd64
IMAGE ?= yard:dev
PLATFORMS ?= linux/amd64,linux/arm64

.PHONY: suite-check dev check backend-test build backend-build docker-build icons vm-up vm-test vm-down vm-qemu-up vm-qemu-test vm-qemu-down clean

# Backend on :7080 against the fake host, frontend on :3000 with an /api proxy.
dev:
	./scripts/dev.sh

check:
	./scripts/check.sh

# Conformance of a suite app with docs/api/suite-accounts.md: make suite-check APP=drift URL=http://127.0.0.1:8090 SECRET=<64 hex> YARD_URL=https://box.local [STANDALONE=1]
suite-check:
	cd backend && go run ./cmd/suite-check -app "$(APP)" -url "$(URL)" -secret "$(SECRET)" -yard-url "$(YARD_URL)" $(if $(STANDALONE),-standalone)

backend-test:
	cd backend && go test ./...

# The frontend build is embedded in the binary: copy it in, build, then put the placeholder back.
build:
	cd frontend && npm ci && npm run build
	rm -rf backend/internal/web/dist && cp -r frontend/dist backend/internal/web/dist && touch backend/internal/web/dist/.gitkeep
	$(MAKE) backend-build

backend-build:
	cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=$(GOARCH) go build -ldflags "-s -w -X main.Version=$(VERSION)" -o yard ./cmd/yard

# The image for this machine's arch, loaded into the local engine. With buildx, PLATFORMS=... builds several (push
# them with BUILDX_FLAGS=--push; a multi-arch build can't be loaded locally).
docker-build:
	@if docker buildx version >/dev/null 2>&1; then \
		if [ -n "$(BUILDX_FLAGS)" ]; then \
			docker buildx build --platform $(PLATFORMS) $(BUILDX_FLAGS) --build-arg VERSION=$(VERSION) -t $(IMAGE) . ; \
		else \
			docker buildx build --load --build-arg VERSION=$(VERSION) -t $(IMAGE) . ; \
		fi; \
	else \
		docker build --build-arg VERSION=$(VERSION) -t $(IMAGE) . ; \
	fi

# The mark at every size from the generated icon files.
# The WSL2 test distro: yard-test (Ubuntu 24.04), or yard-test-debian with VM=debian.
vm-up:
	./scripts/vm.sh up

vm-test:
	./scripts/vm.sh test

vm-down:
	./scripts/vm.sh down

# The same suite in a throwaway QEMU/KVM guest on a Linux machine with Docker and /dev/kvm (scripts/vm-qemu.sh).
vm-qemu-up:
	./scripts/vm-qemu.sh up

vm-qemu-test:
	./scripts/vm-qemu.sh run test

vm-qemu-down:
	./scripts/vm-qemu.sh down

clean:
	rm -f backend/yard
	find backend/internal/web/dist -mindepth 1 ! -name .gitkeep -delete

# The Yard mark's files in frontend/public/icons, from the icon kit (docs/design/mark.md). The output is committed.
.PHONY: icons
icons:
	cd frontend && npm run icons
