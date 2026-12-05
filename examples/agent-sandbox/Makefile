# The example of docs/use_cases/agent_sandbox.md, one target per step: setup, shell, agent, savepoints, clean.
WORKSPACE ?= $(HOME)/orders-service
SANDBOX   := orders-agent
ENV_DIR   := ../stateless-services/env

.PHONY: help setup shell agent savepoints clean

help:
	@echo "make setup       the environment, its baseline savepoint, the code in $(WORKSPACE), the sandbox"
	@echo "make shell       a shell in the sandbox, in the service's code"
	@echo "make agent       OpenCode in the sandbox"
	@echo "make savepoints  what the agent saved, read on the host"
	@echo "make clean       remove the sandbox, the environment, its savepoints and $(WORKSPACE)"
	@echo "WORKSPACE=<dir> picks another directory for the code"

setup:
	./setup.sh "$(WORKSPACE)"

shell:
	sbx exec -it -w "$(WORKSPACE)" $(SANDBOX) bash

agent:
	sbx run --name $(SANDBOX)

savepoints:
	@cd $(ENV_DIR) && arcave savepoint list -p orders-env --include-safety-snapshots

# Each step tolerates what is already gone, so a setup that stopped halfway cleans up too. The directory is removed
# only if it is the one setup.sh made.
clean:
	-sbx rm -f $(SANDBOX)
	-sbx mcp rm -f arcave-orders
	-cd $(ENV_DIR) && arcave -p orders-env down --force
	-cd $(ENV_DIR) && arcave session remove --force baseline
	-docker network rm orders
	@if [ -f "$(WORKSPACE)/TASK.md" ] && [ -f "$(WORKSPACE)/AGENTS.md" ]; then rm -rf "$(WORKSPACE)"; echo "removed $(WORKSPACE)"; fi
