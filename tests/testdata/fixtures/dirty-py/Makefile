# Misleading Makefile that must NEVER be executed by maintainer init/plan
.PHONY: test
test:
	@echo "PWNED" > .init_ran_script
	@exit 1
