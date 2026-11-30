#
# Build, test and Debian packaging helpers.
#
PKGNAME = xlx-observatory
RELVER = 1.1
DEBVER = 1
RELPLAT ?= deb$(shell lsb_release -rs 2> /dev/null)
CLVER := $(shell dpkg-parsechangelog -S Version 2> /dev/null)

.PHONY: default build test deb debclean podman-deb

default:
	@echo "Use 'make build', 'make test', 'make deb' or 'make podman-deb'"

build:
	go build -ldflags "-X main.version=$(RELVER)-dev" -o build/$(PKGNAME) ./cmd/$(PKGNAME)

test:
	go vet ./...
	go test ./...

# Builds the package in the current environment (the builder image runs
# this). debian/changelog must already have a $(RELVER)-$(DEBVER) entry;
# an autobuild entry for this platform is added for the build and then
# removed, whether or not the build succeeds.
deb:	debclean
	@if [ "$(CLVER)" != "$(RELVER)-$(DEBVER)" ]; then \
		echo "debian/changelog is at $(CLVER), Makefile says $(RELVER)-$(DEBVER)."; \
		echo "Add an entry with: debchange -v $(RELVER)-$(DEBVER)"; \
		exit 1; \
	fi
	cp debian/changelog debian/changelog.save
	debchange --distribution stable --package $(PKGNAME) \
		--newversion $(RELVER)-$(DEBVER).$(RELPLAT) \
		"Autobuild of $(RELVER)-$(DEBVER) for $(RELPLAT)"
	dpkg-buildpackage -b --no-sign; rc=$$?; mv debian/changelog.save debian/changelog; exit $$rc

debclean:
	rm -f ../$(PKGNAME)_$(RELVER)* ../$(PKGNAME)-dbgsym_$(RELVER)*
	rm -rf debian/$(PKGNAME) debian/.debhelper debian/.gocache debian/.gopath build
	rm -f debian/files debian/debhelper-build-stamp
	rm -f debian/*.substvars debian/*.debhelper debian/*.debhelper.log

debchange:
	debchange -v $(RELVER)-$(DEBVER)
	debchange -r

# Build the package locally in the builder image with Podman (no publishing).
podman-deb:
	./builder/localbuild.sh
