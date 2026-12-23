#!/bin/sh
# Writes docs/ from the provider's schema and the examples in examples/.
# Usage: scripts/docs.sh
#
# The generator, tfplugindocs, would by default download a Terraform binary to
# ask the provider for its schema. This provider is for OpenTofu only, so the
# schema is taken from the installed tofu and handed over as a file.
set -eu

TFPLUGINDOCS=github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v0.25.0

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

go build -C "$root" -o "$work/terraform-provider-contabo" .

# dev_overrides makes tofu start the binary just built instead of looking for a
# release in the registry.
cat > "$work/tofurc" <<RC
provider_installation {
  dev_overrides {
    "ezintz/contabo" = "$work"
  }
  direct {}
}
RC
# The configuration gets a directory of its own: tofu reads every *.tf and
# *.tofu.json beside it as configuration, the schema written below included.
mkdir "$work/config"
cat > "$work/config/main.tf" <<TF
terraform {
  required_providers {
    contabo = {
      source = "ezintz/contabo"
    }
  }
}
TF
TF_CLI_CONFIG_FILE="$work/tofurc" tofu -chdir="$work/config" providers schema -json > "$work/from-tofu.json"

# tofu files the schema under registry.opentofu.org/ezintz/contabo; the
# generator only looks under the bare provider name.
python3 -I -c '
import json, sys
schema = json.load(open(sys.argv[1]))
(address, provider), = schema["provider_schemas"].items()
schema["provider_schemas"] = {"contabo": provider}
json.dump(schema, open(sys.argv[2], "w"))
' "$work/from-tofu.json" "$work/schema.json"

cd "$root"
rm -rf docs
go run "$TFPLUGINDOCS" generate \
	--provider-name contabo \
	--rendered-provider-name Contabo \
	--providers-schema "$work/schema.json"

# The generator explains write-only arguments and imports with sentences about
# Terraform and links to HashiCorp's documentation. Point them at OpenTofu.
find docs -name '*.md' -exec sed -i.bak \
	-e 's|\[`terraform import` command\](https://developer.hashicorp.com/terraform/cli/commands/import)|[`tofu import` command](https://opentofu.org/docs/cli/commands/import/)|' \
	-e 's|\[Write-only arguments\](https://developer.hashicorp.com/terraform/language/resources/ephemeral#write-only-arguments) are supported in Terraform 1.11 and later.|[Write-only arguments](https://opentofu.org/docs/language/ephemerality/write-only-attributes/) need OpenTofu 1.11 or later.|' \
	-e 's|\[Write-only\](https://developer.hashicorp.com/terraform/language/resources/ephemeral#write-only-arguments)|[Write-only](https://opentofu.org/docs/language/ephemerality/write-only-attributes/)|g' \
	{} +
find docs -name '*.bak' -delete

if grep -rniE 'hashicorp\.com|terraform (1\.|cli|import|apply|plan)' docs; then
	echo "docs/ still sends readers to Terraform; see the lines above" >&2
	exit 1
fi
