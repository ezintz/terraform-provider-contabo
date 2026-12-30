# Security

Report a vulnerability in private, with
[a report on GitHub](https://github.com/ezintz/terraform-provider-contabo/security/advisories/new).
Please do not open a public issue for it, and leave credentials, state files and
account data out of the report.

Only the newest release gets fixes.

This provider is not made by Contabo. A vulnerability in Contabo's API or
customer panel is for Contabo to fix.

## Checking a downloaded release

`tofu init` checks the GPG signature by itself. For versions after `v0.3.0`, you
can also check a downloaded file's attestation with:

    gh attestation verify FILE \
      --repo ezintz/terraform-provider-contabo \
      --signer-workflow ezintz/terraform-provider-contabo/.github/workflows/build.yml \
      --source-ref refs/tags/vX.Y.Z \
      --deny-self-hosted-runners

Here `X.Y.Z` is the version of the file.
