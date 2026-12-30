set shell := ["bash", "-euo", "pipefail", "-c"]

# Raising it can rename generated types, so regenerate and run the tests.
oapi_codegen := "github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0"
govulncheck := "golang.org/x/vuln/cmd/govulncheck@v1.11.0"

# The released version users upgrade from.
upgrade_from := "0.2.0"

# The version of Contabo's own provider that the migration guide begins with.
migrate_from := "0.1.44"

_default:
    @just --list

# Compile everything
build:
    go build ./...

# The default limit, 10 minutes, is about what the tests take.
# Run every resource against the stand-in for Contabo; needs no account and orders nothing
test:
    go test ./... -count=1 -timeout 30m

# Create every resource with a released version, built from its git tag, and check that this code plans nothing
test-upgrade:
    go test ./internal/provider -run TestUpgradeFromARelease -count=1 -timeout 30m -upgrade-from {{ upgrade_from }}

# Take the steps of docs/guides/migration.md from the start, with Contabo's own provider, which is downloaded
test-migration:
    go test ./internal/provider -run TestMigrationFromContabosProvider -count=1 -migrate-from {{ migrate_from }}

# Test the release scripts with throwaway keys and a local repository
test-release:
    scripts/test-release.sh

# Test verify-release.sh with throwaway keys and a stand-in for gh
test-publish:
    scripts/test-publish.sh

# Check the Go code
lint:
    golangci-lint run

# Look for known vulnerabilities in code that is really called, in the plugin, its tools and its tests
vuln:
    go run {{ govulncheck }} -test ./...

# Rewrite the client from the stored API description and api/corrections.go
generate:
    #!/usr/bin/env bash
    set -euo pipefail
    corrected=$(mktemp -d)
    trap 'rm -rf "$corrected"' EXIT
    go run ./internal/tools/corrected > "$corrected/contabo-v1.yaml"
    go run {{ oapi_codegen }} -config api/oapi-codegen.yaml "$corrected/contabo-v1.yaml"
    go run ./internal/tools/answers > "$corrected/answers.gen.go"
    mv "$corrected/answers.gen.go" internal/contabo/answers.gen.go

# Rewrite api/coverage.md, the list of which object calls which operation
coverage:
    go test ./internal/provider -run TestEveryOperationIsUsed -count=1 -update

# Rewrite docs/ from the schema and examples/; needs python3
docs:
    scripts/docs.sh

# Fetch Contabo's current API description, show what changed and regenerate the client
update-api: && generate
    curl -fsSL -o api/contabo-v1.new.yaml https://api.contabo.com/api-v1.yaml
    go run ./internal/tools/apidiff api/contabo-v1.yaml api/contabo-v1.new.yaml || true
    mv api/contabo-v1.new.yaml api/contabo-v1.yaml

# Build the plugin into Go's bin directory; README.md says how to make tofu use it
install:
    go install .
