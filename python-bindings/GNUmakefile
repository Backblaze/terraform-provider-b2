NAME=py-terraform-provider-b2
DIR=b2_terraform
EGG_INFO=${NAME}.egg-info
SPEC=${NAME}.spec
OS=$(shell python -c "import platform; print(platform.system())")
STATICX?=1

default: build

.PHONY: _bootstrap-pip deps build-deps format lint testacc clean build

_bootstrap-pip:
	@python -m pip install --upgrade -r requirements-bootstrap.txt

deps: _bootstrap-pip
	@python -m pip install -r requirements-dev.txt

build-deps: _bootstrap-pip
	@python -m pip install -r requirements-build.txt

format:
	@ruff format ${DIR}

lint:
	@ruff check ${DIR}
	@python ../scripts/check-headers.py '**/*.py'

testacc: build

clean:
	@rm -rf build dist ${EGG_INFO}

build:
	@pyinstaller ${SPEC}
ifeq ($(OS)$(STATICX), Linux1)
	@mv -f dist/py-terraform-provider-b2 dist/py-terraform-provider-b2-linked
	@staticx --strip --loglevel INFO dist/py-terraform-provider-b2-linked dist/py-terraform-provider-b2
	@rm -f dist/py-terraform-provider-b2-linked
endif
ifeq ($(OS), Windows)
	@mv -f dist/py-terraform-provider-b2.exe dist/py-terraform-provider-b2
endif
ifneq ($(origin CI), undefined)
	@echo "version=$(subst refs/tags/v,,${GITHUB_REF})" > "${GITHUB_OUTPUT}"
endif

install: build

docs: build

docs-lint: build

all: deps lint build
