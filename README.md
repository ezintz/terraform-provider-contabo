# OpenTofu provider for Contabo

Manages what [Contabo's API](https://api.contabo.com/) offers from
[OpenTofu](https://opentofu.org): servers, snapshots, images, firewalls, private
networks, object storage, DNS, domains, users and roles.

> **An early release.** The provider is in the OpenTofu registry as
> [`ezintz/contabo`](https://search.opentofu.org/provider/ezintz/contabo/latest);
> [release-notes/](release-notes/) says what is new in each version. Every one of
> the 163 operations of Contabo's API is called by a resource, a data source or an ephemeral resource
> ([api/coverage.md](api/coverage.md) lists which), and each is tested against a
> stand-in that checks requests and answers against Contabo's API description.
>
> Against a real account: every data source that reads was
> run; servers, an image, a firewall with servers, a DNS zone, an object
> storage, reverse DNS names, a role and a user were imported with no change
> planned; tags, secrets, an unassigned firewall, roles and a `TXT` record were
> created, changed and deleted. This was done with v0.1.0. Not yet run against the
> real API: writing other types of DNS records, `contabo_dns_records`, destroying a
> DNS zone with `force_destroy`, reverse DNS names, users, domains, troubleshooting
> runs, and everything that orders or cancels, add-ons included.

This provider is built for OpenTofu 1.11 and later only. Every change is tested
with 1.11, 1.12 and 1.13. Terraform is neither tested nor supported. The word
appears in the repository name and in the name of the plugin file because
OpenTofu and its registry look for `terraform-provider-<name>`.

It is not made or endorsed by Contabo. Contabo publishes
[a provider of its own](https://github.com/contabo/terraform-provider-contabo),
which covers fewer of its API's objects; [comparison/](comparison/README.md) lists every
difference with its evidence. The configuration and state of one do not
work with the other; [the migration guide](docs/guides/migration.md) shows how to
move over without ordering or cancelling anything.

## Use

```hcl
terraform {
  required_providers {
    contabo = {
      source  = "ezintz/contabo"
      version = "~> 0.3"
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

### What there is

[docs/](docs/) has a page with an example for each of the 38 resources, 76 data
sources and 2 ephemeral resources.

| Area | Resources |
| --- | --- |
| Servers | `contabo_instance`, and one each to restart it, boot it into the rescue system, reset its password and move it to another region |
| Images and snapshots | `contabo_image`, `contabo_snapshot`, `contabo_snapshot_rollback` |
| Network | `contabo_firewall`, `contabo_private_network`, and the assignment of a server to a firewall, a private network or a VIP |
| DNS | `contabo_dns_zone`, `contabo_dns_record`, `contabo_dns_records`, `contabo_ptr_record` |
| Domains | `contabo_domain`, `contabo_domain_handle`, `contabo_domain_dnssec`, `contabo_domain_auth_code`, `contabo_domain_transfer_out` |
| Object storage | `contabo_object_storage`, `contabo_object_storage_credential_regeneration` |
| Users and roles | `contabo_user`, `contabo_role`, `contabo_account_default`, and one each for a user's client secret, password reset, e-mail verification, e-mail change and recovery codes |
| Tags and secrets | `contabo_tag`, `contabo_tag_assignment`, `contabo_secret` |
| Troubleshooting | `contabo_check`, `contabo_check_collection`, `contabo_remedy` |

Every object can also be read with a data source, alone and as a list, and each
of Contabo's 17 audit logs has one.

### What costs money

Creating a server, an object storage, a private network or a domain orders it,
and Contabo bills it. Contabo's API cannot delete a server, an object storage or
a domain: destroying such a resource cancels it to the end of its term. A
change that replaces one of them (the plan says "must be replaced") therefore
cancels the old one and orders a new one.

### When Contabo asks to wait

A call Contabo refuses because there were too many is repeated, up to four
times. The provider waits before each repeat as long as Contabo asks for in the
answer's `Retry-After`, given in seconds or as a date, up to 5 minutes. OpenTofu
shows nothing while a call waits, so a long wait looks like a run that hangs.
When Contabo asks for more than 5 minutes, the provider therefore stops at once
and the error says how long Contabo wants to be left alone; an earlier try would
only be refused again. The same goes for the login, and there for all calls at
once: none of them logs in again before the time Contabo asked for is over.
Ctrl-C ends a wait early.

### When the answer to a call is lost

A gateway error (502, 503, 504), an internal error or a broken connection leaves
open whether Contabo did what it was asked. The provider repeats only calls that do
no more when they run twice. Two others need care:

- **Installing a server again** erases its disk. The provider sends that call once,
  and looks at the server while it waits for the answer and for about a minute after
  losing it. If nothing shows that Contabo is carrying it out, the apply fails and
  the state file notes the call, with its request id and the values, of `user_data`
  only a digest. The next plan looks again, in Contabo's audit log and at the image
  the server reports. If the server was installed, the new values are recorded and
  nothing is installed. If the image was to change and the old one is still there
  after 15 minutes, the call is sent again. If neither can be told, the plan fails
  and nothing is erased; the error says what to check and how to go on:
  - the server was installed: `tofu state rm` and `tofu import` it, after which the
    next apply records the values of the configuration without installing;
  - it was not: set `CONTABO_INSTALL_AGAIN` to the request id in the error for the
    next plan and apply (several ids are separated by commas).

  What this relies on was seen at Contabo. A server given another
  image reported it, and the status `installing`, at the first look after the call,
  and `running` about 30 seconds later. The audit log had an entry at the moment of the
  call, also when the image stayed the same. That
  the log names the request id the client sent was shown with a tag; the log of servers
  has the same fields, and everything seen in it fits. Contabo promises none of this,
  so a missing entry alone does not count as "not installed". The 15 minutes are a
  choice and not a figure from Contabo: they leave room for a call that is accepted
  but has to wait for its turn, which nobody has seen.

  If the log shows that somebody else has begun to install the server since the lost
  call, the plan fails as well, because installing again could erase their work.
- **Ordering a server** or anything else that costs money is also sent once, but
  only for a server and its add-ons does the provider look what became of it. It reads
  Contabo's audit log for about a minute and goes on when the log has the order under
  its request id. If it has not, the apply fails and the state notes the order: that of
  a server as an entry without an id, whose `error_message` has the request id. Nothing
  more is ordered until this is settled. Every plan looks again for a server, and the
  next apply for add-ons, and the error says how to go on:
  - it was ordered: `tofu state rm` and `tofu import` it;
  - it was not: set `CONTABO_ORDER_AGAIN` to the request id in the error for the next
    plan and apply.

  An entry in the log is proof, a missing one is not. That the log names the request id
  the client sent, and at once, was seen with a tag. Its entries for
  new servers have the same fields, but no order was watched, and for add-ons not even
  an entry was seen.

  For an object storage, a private network or a domain, look into the customer panel
  before applying again, or a second one may be ordered.

## Develop

[mise](https://mise.jdx.dev) installs the tools (`mise trust && mise install`). No Contabo account is
needed, and nothing is ordered.

    just test          # every resource against a stand-in for Contabo, through the installed tofu
    just test-upgrade  # state and configurations of the released version keep working; needs its git tag
    just lint
    just vuln          # look for known vulnerabilities in the code that is called
    just generate      # rewrite the client from api/contabo-v1.yaml
    just coverage      # rewrite api/coverage.md
    just docs          # rewrite docs/ from the schema and examples/
    just update-api    # fetch Contabo's current API description and regenerate
    go run ./internal/tools/livecheck   # read a real account and report where Contabo's answers differ from its description

How the pieces fit:

- `api/contabo-v1.yaml` is Contabo's own description of its API, stored unchanged.
  `api/corrections.go` lists where the real API was seen to answer differently;
  the client and the tests use the description with those corrections applied.
- `internal/contabo` is the client. `api.gen.go` is generated from the
  description; `client.go` adds what the description cannot say: the login, a
  request id per call, and which failed calls are safe to repeat. Of the
  calls to the API, a refused `POST` is only repeated on "too many requests",
  because repeating it after a gateway error could order a second server. The same
  holds for every `PUT` not named in the list in that file, such as the ones that
  install a server again or replace the client secret, and for refusing the transfer
  of a domain. After an internal error, 500, only a `GET` is repeated. The login goes
  to another server and has a rule of its own: though a `POST`, it is repeated after
  "too many requests", every 5xx answer and a broken connection, because it changes
  nothing.

  A redirect is followed and the last answer counts. It is a success with any 2xx.
  When that is another status than the description documents for the operation
  (`answers.gen.go`, also generated), the call counts all the same and a warning goes
  to the log, which `TF_LOG_PROVIDER=WARN` shows. A change that succeeded without
  the data the provider needs from the answer, such as the id of a new object, ends in
  an error that says that it may have been made. After 307 and 308 a call that changes
  something is sent to the new address unchanged. After 303 the result is fetched
  from there. After 301 and 302 such a call fails: servers mean both "not here" and
  "done, look there" by them, and the `GET` that Go sends by itself would succeed
  although nothing was changed.
- `internal/provider` holds one file per resource or data source.
- `internal/fakeapi` is the stand-in for Contabo the tests run against. It checks
  every request and every one of its own answers against the description.
- A test fails when an operation of the description is called by nothing, and a
  weekly workflow opens an issue when Contabo changes the description.

To try a local build, run `just install` and point OpenTofu at Go's bin directory
in `~/.tofurc`:

```hcl
provider_installation {
  dev_overrides {
    "ezintz/contabo" = "/Users/you/go/bin"
  }
  direct {}
}
```

## Security

[SECURITY.md](SECURITY.md) says how to report a vulnerability in private.

## Licence

[MPL-2.0](LICENSE)
