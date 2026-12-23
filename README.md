# OpenTofu provider for Contabo

Manages what [Contabo's API](https://api.contabo.com/) offers from
[OpenTofu](https://opentofu.org): servers, snapshots, images, firewalls, private
networks, object storage, DNS, domains, users and roles.

> **In development.** The aim is one resource or data source for each of the
> 163 operations of Contabo's API. [api/coverage.md](api/coverage.md) lists
> which exist today; there is no release yet.

This provider is built and tested for OpenTofu 1.11 and later only. Terraform is
neither tested nor supported. The word appears in the repository name and in the
name of the plugin file because OpenTofu and its registry look for
`terraform-provider-<name>`.

It is not made or endorsed by Contabo. Contabo publishes
[a provider of its own](https://github.com/contabo/terraform-provider-contabo),
which covers fewer of its API's objects.

## Use

```hcl
terraform {
  required_providers {
    contabo = {
      source = "ezintz/contabo"
    }
  }
}

provider "contabo" {}

resource "contabo_tag" "web" {
  name  = "web"
  color = "#0A78C3"
}
```

### Credentials

Contabo's API wants four values, all on the
[API details page](https://my.contabo.com/api/details) of the customer panel.
The API password is set on that page and is not the password of the panel.

Each value is taken from the first place that has it:

1. the argument in the `provider` block: `client_id`, `client_secret`, `api_user`,
   `api_password`;
2. the environment variable: `CONTABO_CLIENT_ID`, `CONTABO_CLIENT_SECRET`,
   `CONTABO_API_USER`, `CONTABO_API_PASSWORD`;
3. `~/.cntb.yaml`, the file Contabo's command line tool `cntb` keeps them in.

Keep them out of files that go into version control: use the environment
variables or the `cntb` file.

### What costs money

Creating a server, an object storage, a private network or a domain orders it,
and Contabo bills it. Contabo's API cannot delete these: destroying such a
resource cancels it to the end of its term.

## Develop

Needs Go and OpenTofu, nothing else: no Contabo account, and nothing is ordered.

    make test        # every resource against a stand-in for Contabo, through the installed tofu
    make lint
    make generate    # rewrite the client from api/contabo-v1.yaml
    make coverage    # rewrite api/coverage.md
    make update-api  # fetch Contabo's current API description and regenerate

How the pieces fit:

- `api/contabo-v1.yaml` is Contabo's own description of its API, stored unchanged.
- `internal/contabo` is the client. `api.gen.go` is generated from the
  description; `client.go` adds what the description cannot say: the login, a
  request id per call, and which failed calls are safe to repeat (a refused
  `POST` is only repeated on "too many requests", because repeating it after a
  gateway error could order a second server).
- `internal/provider` holds one file per resource or data source.
- `internal/fakeapi` is the stand-in for Contabo the tests run against. It checks
  every request and every one of its own answers against the description.
- A test fails when an operation of the description is called by nothing, and a
  weekly workflow opens an issue when Contabo changes the description.

To try a local build, run `make install` and point OpenTofu at Go's bin directory
in `~/.tofurc`:

```hcl
provider_installation {
  dev_overrides {
    "ezintz/contabo" = "/Users/you/go/bin"
  }
  direct {}
}
```

## Licence

[MPL-2.0](LICENSE)
