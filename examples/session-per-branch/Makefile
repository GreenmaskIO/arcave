# The example of docs/use_cases/session_per_branch.md: setup makes the repository and the environment, clean removes them.
WORKSPACE ?= $(HOME)/rental

.PHONY: help setup clean

help:
	@echo "make setup   a git repository in $(WORKSPACE) with two feature branches, and MySQL with Sakila beside it"
	@echo "make clean   remove the environment, its savepoints and $(WORKSPACE)"
	@echo "WORKSPACE=<dir> picks another directory"

setup:
	./setup.sh "$(WORKSPACE)"

# Each step tolerates what is already gone, so a setup that stopped halfway cleans up too. The directory is removed
# only if it is the one setup.sh made.
clean:
	-cd "$(WORKSPACE)" && arcave -p rental down --force
	-docker network rm rental
	@if [ -f "$(WORKSPACE)/post-checkout" ] && [ -f "$(WORKSPACE)/compose.yaml" ]; then rm -rf "$(WORKSPACE)"; echo "removed $(WORKSPACE)"; fi
