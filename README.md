# Messaging App Monorepo

This repository contains:

- `services/api`: HTTP API skeleton (Go)
- `services/ws`: WebSocket gateway skeleton (Go)
- `apps/mobile`: Mobile app workspace (Flutter recommended)
- `infra`: Docker Compose for local dependencies

## Prerequisites
- Go 1.22+
- Docker Desktop (for Compose) [optional initially]
- Flutter 3.x (for mobile app)

## Quickstart
```bash
make tidy
make api-run    # http://localhost:8080/healthz
make ws-run     # ws://localhost:8090/ws
```

## Mobile App
Install Flutter, then scaffold:
```bash
cd apps
flutter create mobile
```

## Notes
- Services are placeholders for further development (auth, E2EE, presence, groups, media).
- No secrets committed; use environment variables and a vault in real deployments.
# bechat-messaging-app
