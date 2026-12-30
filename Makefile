# The version of oapi-codegen that internal/contabo/api.gen.go was written
# with. Raising it can rename generated types, so regenerate and run the tests.
OAPI_CODEGEN = github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0

GOVULNCHECK = golang.org/x/vuln/cmd/govulncheck@v1.11.0

.PHONY: build test test-upgrade lint generate coverage docs update-api install vuln

build:
	go build ./...

# Runs every resource against the stand-in for Contabo, through the installed
# tofu. Needs no account and orders nothing.
test:
	go test ./... -count=1 -timeout 30m

# Creates every resource with a released version of the plugin, built from its
# git tag, and goes on with this code: nothing may be planned. The version is
# the one users upgrade from.
UPGRADE_FROM = 0.2.0

test-upgrade:
	go test ./internal/provider -run TestUpgradeFromARelease -count=1 -timeout 30m -upgrade-from $(UPGRADE_FROM)

lint:
	golangci-lint run

# Fails when code that is really called has a known vulnerability, in the
# plugin, its tools or its tests.
vuln:
	go run $(GOVULNCHECK) -test ./...

# Rewrites the client from the stored API description, corrected where the
# real API was seen to answer differently (api/corrections.go).
generate:
	corrected=$$(mktemp -d) && trap 'rm -rf "$$corrected"' EXIT && \
	go run ./internal/tools/corrected > "$$corrected/contabo-v1.yaml" && \
	go run $(OAPI_CODEGEN) -config api/oapi-codegen.yaml "$$corrected/contabo-v1.yaml" && \
	go run ./internal/tools/answers > "$$corrected/answers.gen.go" && \
	mv "$$corrected/answers.gen.go" internal/contabo/answers.gen.go

# Rewrites api/coverage.md, the list of which object calls which operation.
coverage:
	go test ./internal/provider -run TestEveryOperationIsUsed -count=1 -update

# Rewrites docs/ from the schema and examples/. Needs tofu.
docs:
	scripts/docs.sh

# Fetches Contabo's current API description, shows what changed and
# regenerates the client.
update-api:
	curl -fsSL -o api/contabo-v1.new.yaml https://api.contabo.com/api-v1.yaml
	go run ./internal/tools/apidiff api/contabo-v1.yaml api/contabo-v1.new.yaml || true
	mv api/contabo-v1.new.yaml api/contabo-v1.yaml
	$(MAKE) generate

# Builds the plugin into Go's bin directory. To make tofu use it, name that
# directory in a dev_overrides block of ~/.tofurc (see README.md).
install:
	go install .

# Carries out docs/guides/migration.md, beginning with Contabo's own provider,
# which is downloaded. `make test` does the same without that beginning.
MIGRATE_FROM = 0.1.44

.PHONY: test-migration test-release test-publish
test-migration:
	go test ./internal/provider -run TestMigrationFromContabosProvider -count=1 -migrate-from $(MIGRATE_FROM)

# Tests the release scripts with throwaway keys and a local repository.
test-release:
	scripts/test-release.sh

# Tests verify-release.sh with throwaway keys and a stand-in for gh.
test-publish:
	scripts/test-publish.sh
