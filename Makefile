.PHONY: lab lab-ansible lab-bench lab-model
lab:
	bash lab/run.sh

lab-ansible:
	bash lab/run.sh --ansible

lab-bench:
	bash lab/run.sh --bench

lab-model:
	bash lab/run.sh --model

.PHONY: backend frontend test demo
backend:
	cd backend && go build -tags=nomsgpack -o cmdb .
frontend:
	cd frontend && npm ci && npm run build
test:
	cd backend && go test -count=1 -tags=nomsgpack ./...
demo:
	docker compose -f compose.demo.yaml up --build
