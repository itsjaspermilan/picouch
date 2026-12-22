VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
ARCH ?= arm64
HOST ?= vm
LDFLAGS := -s -w -X main.version=$(VERSION)

# Deploy targets: "vm" is the local dev VM (see docs/development.md); anything else is user@host.
ifeq ($(HOST),vm)
SSH := ssh -p 2222 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null
TARGET := picouch@localhost
DEPLOY_ARCH := amd64
else
SSH := ssh
TARGET := $(HOST)
DEPLOY_ARCH := $(ARCH)
endif

.PHONY: all ui daemon test check deploy fake-tv clean

all: daemon

ui:
	cd ui && npm ci --silent && npm run build

daemon: ui
	cd daemon && CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) go build -trimpath -ldflags '$(LDFLAGS)' -o ../build/picouchd-linux-$(ARCH) ./cmd/picouchd

test: ui
	cd ui && npm test
	cd daemon && go vet ./... && go test ./...

check:
	cd ui && npm run check

deploy:
	$(MAKE) daemon ARCH=$(DEPLOY_ARCH)
	rsync -az -e "$(SSH)" build/picouchd-linux-$(DEPLOY_ARCH) install/install.sh $(TARGET):/tmp/
	$(SSH) $(TARGET) 'sudo bash /tmp/install.sh --binary /tmp/picouchd-linux-$(DEPLOY_ARCH)'

# Development only: a pretend TV on a virtual HDMI-CEC bus in the VM (see docs/development.md).
fake-tv:
	rsync -az -e "$(SSH)" scripts/fake-tv.sh $(TARGET):/tmp/
	$(SSH) $(TARGET) 'sudo bash /tmp/fake-tv.sh'

clean:
	rm -rf build daemon/internal/web/dist
