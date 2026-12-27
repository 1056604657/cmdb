.PHONY: lab lab-ansible lab-bench lab-model
lab:
	bash lab/run.sh

lab-ansible:
	bash lab/run.sh --ansible

lab-bench:
	bash lab/run.sh --bench

lab-model:
	bash lab/run.sh --model
.PHONY: demo offline test-app
demo:
	bash lab/demo.sh

offline:
	python3 lab/standalone.py cmdb-offline.html

test-app:
	python3 manage.py test
