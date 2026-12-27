.PHONY: lab lab-ansible lab-bench
lab:
	bash lab/run.sh

lab-ansible:
	bash lab/run.sh --ansible

lab-bench:
	bash lab/run.sh --bench
