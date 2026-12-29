.PHONY: backend frontend test demo
backend:
	cd backend && go build -tags=nomsgpack -o cmdb .
frontend:
	cd frontend && npm ci && npm run build
test:
	cd backend && go test -count=1 -tags=nomsgpack ./...
demo:
	docker compose -f compose.demo.yaml up --build
