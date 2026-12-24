---
page_title: "Moving from Contabo's own provider"
subcategory: ""
description: |-
  How to move servers and other objects from contabo/contabo to ezintz/contabo without ordering, cancelling or reinstalling anything.
---

# Moving from Contabo's own provider

Contabo publishes a provider of its own, `contabo/contabo`. Its resources have
nearly the same names as the ones here, but other arguments and another state, so
changing `source` alone does not work. The way over is to make OpenTofu forget
the objects and to import them again. Neither changes anything at Contabo: the
servers keep running.

**What can go wrong is paid for.** A server missing from the imports is ordered a
second time. A server whose configuration does not match is cancelled and
replaced, or installed again, which erases its disk. All of this shows in the
plan, so do not apply one that differs from what [step 6](#6-check-the-plan)
describes, and do not use `-auto-approve`.

The steps and the examples were carried out from version 0.1.44 of Contabo's
provider with OpenTofu, against a stand-in for Contabo's API and not against a
real account. They cover resources in the root module without `count` or
`for_each`.

You need [jq](https://jqlang.org), which reads the plan in step 6. `jq --version`
shows whether it is installed.

## 1. Start from an empty plan

With Contabo's provider still in place, run `tofu plan` and settle what it shows,
so that later differences come from the move. Nobody else should apply this
configuration until the move is done.

Three differences come back after every apply, because Contabo's provider does not
recognise what Contabo answers. They can stay:

- `contabo_firewall`: a rule with `protocol = "any"` is shown as if `protocol` were
  new, and a rule with `action = "drop"`, which Contabo itself puts at the end of
  every firewall, as if it were to be removed.
- `contabo_object_storage`: `region` changes from `"European Union"` to `"EU"`.

## 2. Save the state and the configuration

```shell
tofu state pull > before-migration.tfstate
```

Keep a copy of the `.tf` files as well, for instance as a commit.

**This file holds passwords in plain text, and so does every plan saved in step 6.**
`sensitive` only hides them on the screen. Work in a directory that only you can
read, keep `*.tfstate`, `*.tfstate.*` and `*.tfplan` out of version control and out
of CI artifacts, and delete the files as shown in [step 8](#8-delete-the-copies).

## 3. Note the ids

```shell
tofu state list
tofu state show contabo_instance.web
```

Do the second for every address. Every resource shows its `id`. Write down a list
of what will be imported, one line for each address as it will be called here, with
its import id. The plan is compared with this list in step 6, so take the ids from
the state, not from the customer panel or from a name: two objects can have the same
name.

These are the ids to import by:

| Contabo's provider | Here | Import id |
| --- | --- | --- |
| `contabo_instance` | `contabo_instance` | its `id` |
| `contabo_image` | `contabo_image` | its `id` |
| `contabo_secret` | `contabo_secret` | its `id` |
| `contabo_tag` | `contabo_tag` | its `id` |
| `contabo_object_storage` | `contabo_object_storage` | its `id` |
| `contabo_instance_snapshot` | `contabo_snapshot` | `<instance_id>/<id>` |
| `contabo_tag_assignment` | `contabo_tag_assignment` | `<tag_id>/<resource_type>/<resource_id>` |
| `contabo_firewall` | `contabo_firewall` | its `id` |
| each of its `instance_ids` | `contabo_firewall_assignment` | `<firewall id>/<instance id>` |
| `contabo_private_network` | `contabo_private_network` | its `id` |
| each of its `instance_ids` | `contabo_private_network_assignment` | `<private network id>/<instance id>` |
| `contabo_object_storage_bucket` | none | see [Buckets](#buckets) |

## 4. Make OpenTofu forget the objects

Name every address of Contabo's provider that `tofu state list` printed, those
that begin with `data.` too:

```shell
tofu state rm contabo_instance.web contabo_firewall.web
```

This changes the state file only. Until step 6 has succeeded, run no `apply`: as
far as OpenTofu knows, the objects do not exist, and it would order them.

If this step is left out, or `tofu state replace-provider` is used in its place,
the plan ends with "Unable to Read Previously Saved State".

## 5. Rewrite the configuration

Change the `provider` block and the resources as shown under
[What to change](#what-to-change), add an `import` block for every object, and
run `tofu init`.

Give every server and object storage `prevent_destroy` while at it. It makes
OpenTofu refuse a plan that would cancel one. It does not stop a second one from
being ordered, nor a reinstallation.

## 6. Check the plan

```shell
tofu plan -out=migration.tfplan
tofu show -json migration.tfplan |
  jq -r '.resource_changes[]? | select(.change.importing) | "\(.address) \(.change.importing.id)"'
```

The second command prints every address with the id it is imported from, one line
for each `import` block, and nothing if the plan imports nothing:

```text
contabo_secret.root 20001
contabo_tag_assignment.web 40001/instance/100001
```

Use this list and not the plan on the screen: there, OpenTofu 1.11 shows the id only
for objects that are also changed.

Go on only if all of this holds:

- The summary reads `Plan: N to import, 0 to add, M to change, 0 to destroy.`, and
  N is the number of your `import` blocks. Anything "to add" is an object without
  an `import` block or with a wrong address in it.
- **Every address is imported from the id your list from step 3 has for it**, both
  halves of an id such as `<firewall id>/<instance id>` included. Nothing else in
  the plan shows a mix-up of two objects that look alike: with the id of another
  secret of the same name, the summary is the same, the value is hidden, and the
  apply overwrites that other secret.
- No warning says that a server "will be installed again and lose its data". The
  summary does not show this: a reinstallation counts as a change.
- The only changes are these:
  - `contabo_instance`: `root_password`, `user_data`, `license`, `period` and add-ons
    appear as new, because Contabo does not report them. The plan warns that they
    "are taken over unchecked". Nothing is installed or ordered for them.
  - `contabo_secret`: `value` appears as new. Contabo is sent the value from your
    configuration once more, so make sure that it is the current one. The plan does
    not show it when it is not.
  - `contabo_firewall`: a single address gains its length, such as `203.0.113.7` to
    `203.0.113.7/32`. It means the same. No port, protocol or other address may
    change.

### If the plan shows something else

Change the configuration to what the server has, not the other way round. Then
delete the saved plan and save a new one:

```shell
rm migration.tfplan
tofu plan -out=migration.tfplan
```

Never leave out `-out`: a plain `tofu plan` shows the corrected plan but leaves the
rejected one in the file, and step 7 would apply that. Then check the new plan from
the beginning of this step.

### Going back

Until the apply, everything can be undone. Put the old `.tf` files back, then:

```shell
tofu state push -force before-migration.tfstate
tofu init
tofu plan
```

`-force` is needed because the saved state is older than the present one.

## 7. Apply it

Look once more at what the file holds. It has to be the plan you accepted:

```shell
tofu show migration.tfplan
```

Then:

```shell
tofu apply migration.tfplan
tofu plan
```

The last plan has to say "No changes". The `import` blocks have done their work
and can be removed.

### Adding a license, a term or an add-on later

What such an argument does depends on whether this provider has changed the server
since the import:

- **Until its first successful change, the server is still taken over unchecked.** A
  server that was imported without any change in step 7 is in this state, for as
  long as nothing is changed. If you add `license`, `period` or an add-on such as
  `backup_add_on = true`, it is only written into the state: **nothing is ordered**,
  so there are no backups. The plan warns that values "are taken over unchecked".
- **After that change**, which can be one in step 7, a new name or the case above,
  the arguments work as the page of `contabo_instance` says:
  `backup_add_on` and `private_networking_add_on` are ordered, and adding `license`, `period` or another
  add-on cancels the server and orders a new one.

To order backups for a server that was imported without a change, change its
`display_name` first, apply that, and only then add `backup_add_on = true`.

## 8. Delete the copies

When the last plan is empty and you no longer want to go back:

```shell
rm -f before-migration.tfstate migration.tfplan
rm -f terraform.tfstate.backup terraform.tfstate.*.backup
```

The second line is for a state in a local file: `tofu state rm` and `tofu state push`
leave copies of it, with the same passwords. Delete plans saved under other names as
well.

## What to change

### Provider

Before:

```terraform
terraform {
  required_providers {
    contabo = {
      source = "contabo/contabo"
    }
  }
}

provider "contabo" {
  oauth2_client_id     = var.contabo_client_id
  oauth2_client_secret = var.contabo_client_secret
  oauth2_user          = var.contabo_user
  oauth2_pass          = var.contabo_password
}
```

After:

```terraform
terraform {
  required_providers {
    contabo = {
      source = "ezintz/contabo"
    }
  }
}

provider "contabo" {
  client_id     = var.contabo_client_id
  client_secret = var.contabo_client_secret
  api_user      = var.contabo_user
  api_password  = var.contabo_password
}
```

| Contabo's provider | Here |
| --- | --- |
| `oauth2_client_id`, `CNTB_OAUTH2_CLIENT_ID` | `client_id`, `CONTABO_CLIENT_ID` |
| `oauth2_client_secret`, `CNTB_OAUTH2_CLIENT_SECRET` | `client_secret`, `CONTABO_CLIENT_SECRET` |
| `oauth2_user`, `CNTB_OAUTH2_USER` | `api_user`, `CONTABO_API_USER` |
| `oauth2_pass`, `CNTB_OAUTH2_PASS` | `api_password`, `CONTABO_API_PASSWORD` |
| `api`, `CNTB_API` | `api_url`, `CONTABO_API_URL` |
| `oauth2_token_url`, `CNTB_OAUTH2_TOKEN_URL` | `token_url`, `CONTABO_TOKEN_URL` |

The values stay the same.

### Servers

Before:

```terraform
resource "contabo_instance" "web" {
  display_name  = "web"
  product_id    = "V153"
  region        = "EU"
  period        = 6
  image_id      = contabo_image.alpine.id
  default_user  = "root"
  ssh_keys      = [contabo_secret.laptop.id]
  root_password = contabo_secret.root.id
  user_data     = "#cloud-config"
}

output "web_ip" {
  value = contabo_instance.web.ip_config[0].v4[0].ip
}
```

After:

```terraform
resource "contabo_instance" "web" {
  display_name  = "web"
  product_id    = "V153"
  region        = "EU"
  image_id      = contabo_image.alpine.id
  default_user  = "root"
  ssh_keys      = [contabo_secret.laptop.id]
  root_password = contabo_secret.root.id
  user_data     = "#cloud-config"

  # Refuses any plan that would cancel the server.
  lifecycle {
    prevent_destroy = true
  }
}

output "web_ip" {
  value = contabo_instance.web.ip_config.v4.ip
}

import {
  to = contabo_instance.web
  id = "100001"
}
```

- `ip_config` is an object with the objects `v4` and `v6`, not a list of lists:
  `ip_config[0].v4[0].ip` becomes `ip_config.v4.ip`. In `additional_ips`, only the
  outer list remains.
- `period` can be `1`, `12` or `24`. Contabo's provider takes other numbers, `3` and
  `6` among them, which are refused here. Leave `period` out then: it only matters
  when a server is ordered.
- `product_id`, `region` and `image_id` have to be what the server has now. If it was
  upgraded in the customer panel, write the new product.
- `existing_instance_id` does not exist; the `import` block does its work.
- `cancel_date` and `add_ons` can only be read. Leave them out.

### Images

`image_url` is called `url`.

Before:

```terraform
resource "contabo_image" "alpine" {
  name        = "alpine"
  image_url   = "https://example.com/alpine.qcow2"
  os_type     = "Linux"
  version     = "3.23"
  description = "For the web servers"
}
```

After:

```terraform
resource "contabo_image" "alpine" {
  name        = "alpine"
  url         = "https://example.com/alpine.qcow2"
  os_type     = "Linux"
  version     = "3.23"
  description = "For the web servers"
}

import {
  to = contabo_image.alpine
  id = "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d"
}
```

### Private networks

`instance_ids` becomes one `contabo_private_network_assignment` for each server.

Before:

```terraform
resource "contabo_private_network" "backend" {
  name         = "backend"
  description  = "Web servers to database"
  region       = "EU"
  instance_ids = [contabo_instance.web.id]
}
```

After:

```terraform
resource "contabo_private_network" "backend" {
  name        = "backend"
  description = "Web servers to database"
  region      = "EU"
}

# One for each number that was in instance_ids.
resource "contabo_private_network_assignment" "web" {
  private_network_id = contabo_private_network.backend.id
  instance_id        = contabo_instance.web.id
}

import {
  to = contabo_private_network.backend
  id = "30001"
}

import {
  to = contabo_private_network_assignment.web
  id = "30001/100001" # <private network id>/<instance id>
}
```

An assignment without its `import` block shows as "to add".

### Firewalls

`instance_ids` becomes one `contabo_firewall_assignment` for each server, and the
blocks inside `rules` become attributes: `rules = { inbound = [{ ... }, { ... }] }`.

Before:

```terraform
resource "contabo_firewall" "web" {
  name         = "web"
  description  = "HTTP for everyone, SSH from the office"
  status       = "active"
  instance_ids = [contabo_instance.web.id]

  rules {
    inbound {
      protocol   = "tcp"
      action     = "accept"
      status     = "active"
      dest_ports = ["80", "443"]
      src_cidr {
        ipv4 = ["0.0.0.0/0"]
        ipv6 = ["::/0"]
      }
    }
    inbound {
      protocol   = "tcp"
      action     = "accept"
      status     = "active"
      dest_ports = ["22"]
      src_cidr {
        ipv4 = ["203.0.113.7"]
      }
    }
    inbound {
      protocol = "any"
      action   = "accept"
      status   = "active"
      src_cidr {
        ipv4 = ["198.51.100.0/24"]
      }
    }
  }
}
```

After:

```terraform
resource "contabo_firewall" "web" {
  name        = "web"
  description = "HTTP for everyone, SSH from the office"
  status      = "active"

  rules = {
    inbound = [
      {
        protocol   = "tcp"
        action     = "accept"
        status     = "active"
        dest_ports = ["80", "443"]
        src_cidr = {
          ipv4 = ["0.0.0.0/0"]
          ipv6 = ["::/0"]
        }
      },
      {
        protocol   = "tcp"
        action     = "accept"
        status     = "active"
        dest_ports = ["22"]
        src_cidr = {
          ipv4 = ["203.0.113.7/32"]
        }
      },
      {
        protocol = "" # any
        action   = "accept"
        status   = "active"
        src_cidr = {
          ipv4 = ["198.51.100.0/24"]
        }
      },
    ]
  }
}

# One for each number that was in instance_ids.
resource "contabo_firewall_assignment" "web" {
  firewall_id = contabo_firewall.web.id
  instance_id = contabo_instance.web.id
}

import {
  to = contabo_firewall.web
  id = "b943b25a-c8b5-4570-9135-4bbaa7615b81"
}

import {
  to = contabo_firewall_assignment.web
  id = "b943b25a-c8b5-4570-9135-4bbaa7615b81/100001" # <firewall id>/<instance id>
}
```

- A single address needs its length: `203.0.113.7/32`, or `/128` for IPv6.
- `protocol = "any"` is written as an empty text.

### Object storages

The block `auto_scaling` becomes an attribute, and its `error_message` goes away.

Before:

```terraform
resource "contabo_object_storage" "backup" {
  region                   = "EU"
  display_name             = "backup"
  total_purchased_space_tb = 0.5

  auto_scaling {
    state         = "enabled"
    size_limit_tb = 1
  }
}
```

After:

```terraform
resource "contabo_object_storage" "backup" {
  region                   = "EU"
  display_name             = "backup"
  total_purchased_space_tb = 0.5

  auto_scaling = {
    state         = "enabled"
    size_limit_tb = 1
  }

  # Refuses any plan that would cancel the storage.
  lifecycle {
    prevent_destroy = true
  }
}

import {
  to = contabo_object_storage.backup
  id = "4a6f95be-2ac0-4e3c-8eed-0dc67afed640"
}
```

### Snapshots

`contabo_instance_snapshot` is called `contabo_snapshot`.

Before:

```terraform
resource "contabo_instance_snapshot" "before_upgrade" {
  instance_id = contabo_instance.web.id
  name        = "before-upgrade"
  description = "State before the database upgrade"
}
```

After:

```terraform
resource "contabo_snapshot" "before_upgrade" {
  instance_id = contabo_instance.web.id
  name        = "before-upgrade"
  description = "State before the database upgrade"
}

import {
  to = contabo_snapshot.before_upgrade
  id = "100001/snap1628603855" # <instance id>/<snapshot id>
}
```

### Secrets, tags and tag assignments

They keep their arguments and only need `import` blocks. The assignment has no
`id` of its own here.

```terraform
resource "contabo_secret" "root" {
  name  = "root"
  type  = "password"
  value = var.root_password
}

resource "contabo_secret" "laptop" {
  name  = "laptop"
  type  = "ssh"
  value = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExampleExampleExampleExampleExampleExample jane"
}

import {
  to = contabo_secret.root
  id = "20001"
}

import {
  to = contabo_secret.laptop
  id = "20002"
}
```

```terraform
resource "contabo_tag" "production" {
  name  = "production"
  color = "#0A78C3"
}

resource "contabo_tag_assignment" "web" {
  tag_id        = contabo_tag.production.id
  resource_type = "instance"
  resource_id   = contabo_instance.web.id
}

import {
  to = contabo_tag.production
  id = "40001"
}

import {
  to = contabo_tag_assignment.web
  id = "40001/instance/100001" # <tag id>/<resource type>/<resource id>
}
```

### Buckets

There is no resource for buckets here. Either let OpenTofu forget the bucket with
`tofu state rm`, which leaves it and its files as they are, and look after it with
an S3 tool. Or keep Contabo's provider for the buckets alone, under a second name.
Then leave them out of the `tofu state rm` in step 4, and use this in place of the
provider block above:

```terraform
terraform {
  required_providers {
    contabo = {
      source = "ezintz/contabo"
    }
    contabo-official = {
      source = "contabo/contabo"
    }
  }
}

provider "contabo" {
  client_id     = var.contabo_client_id
  client_secret = var.contabo_client_secret
  api_user      = var.contabo_user
  api_password  = var.contabo_password
}

provider "contabo-official" {
  oauth2_client_id     = var.contabo_client_id
  oauth2_client_secret = var.contabo_client_secret
  oauth2_user          = var.contabo_user
  oauth2_pass          = var.contabo_password
}
```

```terraform
resource "contabo_object_storage_bucket" "backup" {
  provider          = contabo-official
  name              = "backup"
  object_storage_id = contabo_object_storage.backup.id
}
```

The stand-in has no S3 service, so this was carried out with a tag in the place of
the bucket.

### Data sources

Data sources hold nothing that could be lost and need no import. Several have other
attributes here; `contabo_instance_snapshot` is called `contabo_snapshot`.
