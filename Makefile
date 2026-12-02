# CloudOps build helpers
VERSION ?= 0.1.0
LDFLAGS := -s -w
AGENTS := linux/amd64 linux/arm64 linux/386 windows/amd64 windows/386

.PHONY: all web server agents dist docker clean dev

all: web server agents

web:
	cd web && npm ci && npm run build

server:
	cd server && CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o ../dist/cloudops-server ./cmd/cloudops-server

agents:
	@mkdir -p dist/agents
	@for t in $(AGENTS); do \
		os=$${t%/*}; arch=$${t#*/}; ext=""; [ $$os = windows ] && ext=".exe"; \
		echo "building agent $$os/$$arch"; \
		(cd server && CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" \
			-o ../dist/agents/cloudops-agent-$$os-$$arch$$ext ./cmd/cloudops-agent) || exit 1; \
	done
	@for arch in amd64 386; do \
		echo "building windows client $$arch"; \
		(cd server && CGO_ENABLED=0 GOOS=windows GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS) -H windowsgui" \
			-o ../dist/agents/cloudops-client-windows-$$arch.exe ./cmd/cloudops-client) || exit 1; \
	done

docker:
	docker build -t cloudops:$(VERSION) .

dev:
	@echo "terminal 1: cd server && CLOUDOPS_ADMIN_PASSWORD=Admin@12345 go run ./cmd/cloudops-server"
	@echo "terminal 2: cd web && npm run dev   (http://localhost:5173)"

clean:
	rm -rf dist server/web/dist/assets server/web/dist/index.html
