# Contabo's provider and ezintz/contabo compared

As of 2026-12-25. Compared are

- the official provider `contabo/contabo`, release v0.1.44 of 2026-07-16. Its branch `main` is the same commit (`d408277`; `git diff v0.1.44 main` is empty), so everything here holds for both;
- ours, `ezintz/contabo`, commit `04c09da`, from which v0.2.0 was prepared. Its release v0.1.0 is commit `3155335`. "New since v0.1.0" marks what changed between the two.

Only two things came after `04c09da` and are described here as well: the migration guide was completed, with six more tests, and releases got written notes.

## How to check a statement

A file of the official provider is linked at its tag `v0.1.44`, a file of ours at the commit `04c09da`; the numbers after a colon are lines. `runs/` beside this document holds what the released official binary and ours did when driven against ours' in-repository stand-in for Contabo's API.

**Limit of the runs:** the stand-in follows Contabo's published API description, with corrections in [`api/corrections.go`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/api/corrections.go). No call went to Contabo. A run proves what a provider sends and how it treats an answer. It does not prove what Contabo answers. The stand-in refuses requests that the description does not allow; the real API may be more lenient.

| File | What it does |
| --- | --- |
| [`scripts/compare_test.go.txt`](scripts/compare_test.go.txt) | the scenarios behind `runs/TestCmp*.txt` |
| [`scripts/guide_test.go.txt`](scripts/guide_test.go.txt) | the scenarios behind `runs/TestGuide*.txt`, on the move from one provider to the other |
| [`scripts/schema_diff.py`](scripts/schema_diff.py) | attribute by attribute differences (appendix A) |
| [`scripts/strip_descriptions.py`](scripts/strip_descriptions.py) | compares two schemas without their texts |
| [`scripts/our_schema_behaviour.py`](scripts/our_schema_behaviour.py) | replacement, defaults, validators in ours (appendix B) |
| [`scripts/official_operations.py`](scripts/official_operations.py) | API operations the official provider calls (appendix C) |

To repeat the scenarios, copy the two files into `internal/provider/` without the ending `.txt`, which only keeps `go test ./...` from running them, and give an existing directory for the output. This downloads the official provider and calls nobody else:

```shell
cp comparison/scripts/compare_test.go.txt internal/provider/zz_compare_test.go
cp comparison/scripts/guide_test.go.txt internal/provider/zz_guide_test.go
mkdir -p /tmp/runs
COMPARE_OUT=/tmp/runs go test ./internal/provider -run '^Test(Cmp|Guide)' -count=1 -timeout 30m
```

The run ends in `FAIL`, and that is part of the result: the stand-in fails a scenario in which a provider sends something that Contabo's description does not allow, as the official one does. The outputs are written all the same. Ids made at random differ from those in `runs/`.

The schemas are not here because of their size (about 1 MB) and are called "the schemas" below. To get one, write a configuration that names only the provider, run `tofu init`, and then:

```shell
tofu providers schema -json > official.json   # the same with ezintz/contabo for ours.json
python3 comparison/scripts/schema_diff.py official.json ours.json
```

Also left out are the two repositories, the released binaries, and the issues and pull requests of the official repository, which were read on 2026-12-25.

The third column of each table says "only in ours", "only in the official one" or "both but different".

## The differences that matter most

1. **The official provider v0.1.44 cannot cancel a server or an object storage.** `destroy` ends in "Unexpected API error, no http response" and sends nothing, so the object goes on costing money. See section 5.
2. **It reports success when Contabo refuses a rename or a reinstallation**, and records the new values. See section 4.
3. **It orders a second server when the answer to an order was lost.** Ours looks the order up and otherwise refuses to order again (new since v0.1.0). See section 4.
4. **It fails every plan when an object was deleted elsewhere**, and crashes for an image. Ours plans to create it again. See section 4.
5. **It covers 45 of 163 API operations, ours all 163.** No DNS, domains, users, roles, VIPs, audit logs, server power or troubleshooting in the official one. See section 2.
6. **It marks no attribute as sensitive**, so passwords appear in plans. See section 1.
7. **Only the official one manages S3 buckets, runs with Terraform and older OpenTofu, and has a wide user base.** See section 12.

## 1. Resources and data sources

| | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Resources | 10 | 38 | both but different | the schemas |
| Data sources | 10 | 76 | both but different | the schemas |
| Ephemeral resources | 0 | 2 | only in ours | the schemas |

In both: `contabo_firewall`, `contabo_image`, `contabo_instance`, `contabo_object_storage`, `contabo_private_network`, `contabo_secret`, `contabo_tag`, `contabo_tag_assignment`, and the snapshot, which is `contabo_instance_snapshot` in the official one and `contabo_snapshot` in ours. Each is a resource and a data source in both.

Only in the official one: `contabo_object_storage_bucket`, as resource and data source.

**Resources only in ours (29):**

| Name | What it is (first sentence of its own schema description) |
| --- | --- |
| `contabo_account_default` | Which of the accounts from `contabo_accounts` is the default for the user the provider logs in as. |
| `contabo_check` | Runs one of Contabo's troubleshooting checks on a server, once, and keeps the result. |
| `contabo_check_collection` | Runs a whole set of Contabo's troubleshooting checks on a server, once, and keeps the results. |
| `contabo_dns_record` | One record of a DNS zone. |
| `contabo_dns_records` | Several records of one DNS zone, read together and deleted in one call. |
| `contabo_dns_zone` | A DNS zone on Contabo's name servers. |
| `contabo_domain` | A domain registered through Contabo. |
| `contabo_domain_auth_code` | Asks Contabo for the auth code of a domain, once, when this resource is created. |
| `contabo_domain_dnssec` | The DNSSEC keys deposited at the registry for a domain. |
| `contabo_domain_handle` | A contact, called handle: the person or organization a domain names as its owner, administrator, technical contact or zone contact. |
| `contabo_domain_transfer_out` | Answers another registrar's request to take a domain over, once, when this resource is created. |
| `contabo_firewall_assignment` | Puts one server behind one `contabo_firewall`. |
| `contabo_instance_password_reset` | Sets a new password, new SSH keys or both for the administrator of an installed server, without installing it again. |
| `contabo_instance_region_change` | Asks Contabo to move a server to another region. |
| `contabo_instance_rescue` | Reboots a server into Contabo's rescue system: a Linux that starts in place of the installed operating system, with the server's disk mounted, to repair what no longer starts. |
| `contabo_instance_restart` | Restarts a server. |
| `contabo_object_storage_credential_regeneration` | Replaces the secret key a user has for an object storage, once, when this resource is created. |
| `contabo_private_network_assignment` | Adds one server to one `contabo_private_network`. |
| `contabo_ptr_record` | The reverse DNS name of an address, which mail servers check before they accept mail from it. |
| `contabo_remedy` | Lets Contabo repair a server with one of its remedies, once, when this resource is created, and waits until that is finished. |
| `contabo_role` | A role: a named set of permissions that is given to users through `roles` of `contabo_user`. |
| `contabo_snapshot_rollback` | Puts a server back to a snapshot, once, when this resource is created. |
| `contabo_user` | A person who may log in to the Contabo account. |
| `contabo_user_client_secret` | Replaces the client secret of the API client, once, when this resource is created. |
| `contabo_user_email_change_request` | Asks Contabo to start changing the e-mail address of a user, once, when this resource is created. |
| `contabo_user_email_verification` | Sends a user the e-mail that confirms the e-mail address again, once, when this resource is created. |
| `contabo_user_password_reset` | Sends a user the e-mail with which a new password is set, once, when this resource is created. |
| `contabo_user_recovery_codes_reset` | Makes a user generate new recovery codes for the second factor at the next login, once, when this resource is created. |
| `contabo_vip_assignment` | Puts a VIP address of the account on a server. |

**Data sources only in ours (67):**

| Name | What it is (first sentence of its own schema description) |
| --- | --- |
| `contabo_accounts` | The customer accounts the provider's login can act for: its own and those of other customers who have added it as a user. |
| `contabo_api_permissions` | The parts of Contabo's API a role can be given permissions for, and the actions each one knows. |
| `contabo_check` | One troubleshooting check that was started before, found by its number. |
| `contabo_check_collection` | One set of troubleshooting checks that was started before, found by its number. |
| `contabo_check_collection_template` | One of the sets of troubleshooting checks Contabo offers, found by its number. |
| `contabo_check_collection_templates` | The sets of troubleshooting checks Contabo offers, for use in a `contabo_check_collection`. |
| `contabo_check_collections` | The sets of troubleshooting checks that were run on the account's servers, with their results. |
| `contabo_checks` | The troubleshooting checks that were run on the account's servers. |
| `contabo_data_centers` | Contabo's data centres with their regions, what can be ordered there and their S3 addresses. |
| `contabo_dns_record_audits` | The audit log of DNS records: who created, changed or deleted them, and when. |
| `contabo_dns_records` | The records of one DNS zone, all of them or those a search finds. |
| `contabo_dns_zone` | One DNS zone, found by its name. |
| `contabo_dns_zone_audits` | The audit log of DNS zones: who created, changed or deleted them, and when. |
| `contabo_dns_zones` | All DNS zones of the account, or those that match every filter given. |
| `contabo_domain` | One domain of the account, found by its name. |
| `contabo_domain_audits` | The audit log of domain registrations: who created, changed or deleted them, and when. |
| `contabo_domain_availability` | Whether a domain is free to be registered. |
| `contabo_domain_dnssec_keys` | The DNSSEC keys the name servers of a domain publish right now. |
| `contabo_domain_handle` | One domain contact (handle), found by its id. |
| `contabo_domain_handle_audits` | The audit log of domain contact handles: who created, changed or deleted them, and when. |
| `contabo_domain_handles` | All domain contacts (handles) of the account, or those that match every filter given. |
| `contabo_domain_pending_actions` | Domains another registrar has asked to take over and for which the request is still unanswered. |
| `contabo_domain_suggestions` | Names similar to a wished one that are free to be registered. |
| `contabo_domain_tld_contact_requirements` | What the contacts of a domain must provide under one top-level domain. |
| `contabo_domain_tlds_contact_requirements` | Every top-level domain Contabo sells whose contacts must provide more than the usual details. |
| `contabo_domains` | All domains of the account, or those that match every filter given. |
| `contabo_firewall_audits` | The audit log of firewalls: who created, changed or deleted them, and when. |
| `contabo_firewall_preset_rules` | The sets of rules Contabo offers ready-made for common services such as SSH or HTTPS. |
| `contabo_firewalls` | All firewalls of the account, or those that fit the given filters. |
| `contabo_image_audits` | The audit log of custom images: who created, changed or deleted them, and when. |
| `contabo_image_stats` | How much of the storage for custom images is used. |
| `contabo_images` | The images a server can be installed from: Contabo's standard images and your custom ones. |
| `contabo_instance_action_audits` | The audit log of what was done to servers: starts, stops, restarts, shutdowns, rescue boots and password resets: who created, changed or deleted them, and when. |
| `contabo_instance_audits` | The audit log of servers: who created, changed or deleted them, and when. |
| `contabo_instance_products` | The products a server could be upgraded to, with their prices. |
| `contabo_instance_region_change_check` | Asks Contabo whether a server may be moved to another region, before the move is requested with `contabo_instance_region_change`. |
| `contabo_instances` | All servers (VPS and VDS) of the account, or those that meet every filter given. |
| `contabo_object_storage_audits` | The audit log of object storages: who created, changed or deleted them, and when. |
| `contabo_object_storage_credential` | The S3 access key and secret key a user has for an object storage, found by their number. |
| `contabo_object_storage_credentials` | The S3 access keys and secret keys a user has, for all object storages or for those that match every filter given. |
| `contabo_object_storage_stats` | How full an object storage is. |
| `contabo_object_storages` | All object storages of the account, or those that match every filter given. |
| `contabo_private_network_audits` | The audit log of private networks: who created, changed or deleted them, and when. |
| `contabo_private_networks` | All private networks of the account, or those that fit the given filters. |
| `contabo_ptr_record` | The reverse DNS name of one address. |
| `contabo_ptr_records` | The reverse DNS names of the account's addresses, or those that match every filter given. |
| `contabo_remedies` | The remedies that were run on the account's servers. |
| `contabo_remedy` | One remedy that was started before, found by its number. |
| `contabo_role` | One role, found by its id. |
| `contabo_role_audits` | The audit log of roles: who created, changed or deleted them, and when. |
| `contabo_roles` | All roles of the account, those Contabo provides included, or those that match every filter given. |
| `contabo_secret_audits` | The audit log of secrets (passwords and SSH keys): who created, changed or deleted them, and when. |
| `contabo_secrets` | All secrets (passwords and public SSH keys kept at Contabo) of the account, or those that match a name or type. |
| `contabo_snapshot_audits` | The audit log of snapshots: who created, changed or deleted them, and when. |
| `contabo_snapshots` | All snapshots of one server, or those whose name contains a given text. |
| `contabo_tag_assignment_audits` | The audit log of tag assignments: which tag was put on or taken off which object: who created, changed or deleted them, and when. |
| `contabo_tag_assignments` | Everything a tag is on. |
| `contabo_tag_audits` | The audit log of tags: who created, changed or deleted them, and when. |
| `contabo_tags` | All tags of the account, or those whose name contains a given text. |
| `contabo_user` | One user of the account, found by its id. |
| `contabo_user_audits` | The audit log of users: who created, changed or deleted them, and when. |
| `contabo_user_client` | The API client: the client id and client secret with which tools, this provider included, log in to Contabo's API. |
| `contabo_user_is_password_set` | Whether a user has chosen a password yet. |
| `contabo_users` | All users of the account, or those that match every filter given. |
| `contabo_vip` | One VIP address: a public IPv4 address that is booked in addition to those of the servers and can be put on a server with `contabo_vip_assignment`. |
| `contabo_vip_audits` | The audit log of VIP addresses: who created, changed or deleted them, and when. |
| `contabo_vips` | All VIP addresses of the account, or those that fit the given filters. |

**Ephemeral resources only in ours (2):**

| Name | What it is (first sentence of its own schema description) |
| --- | --- |
| `contabo_account_token` | Tokens with which the provider's login acts for another of the accounts from `contabo_accounts`, for scripts and tools that call Contabo's API there. |
| `contabo_user_sso_token` | A token that logs a browser in to Contabo's customer panel once, as the user the provider logs in as, without a password. |

### Meaning and behaviour of shared resources

Appendix A has every attribute with type and mode. This table has what the schema does not show. In the official provider only `contabo_image.image_url` replaces an object (`ForceNew`, official [`contabo/resource_image.go:53`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_image.go#L53)), and there is no validator, no `Sensitive` and no configurable timeout anywhere (search of `contabo/*.go` of the official provider for `ForceNew`, `Validate`, `Sensitive`, `Timeouts:`).

| Item | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Sensitive attributes | none; the provider's secret and password, `contabo_secret.value` and `user_data` are shown in plans | 24, two of them write-only | both but different | the schemas; `runs/TestCmpRefusedReinstall_official.txt` shows `user_data` in clear |
| Secret kept out of the state | not possible | `value_wo` with `value_wo_version` | only in ours | [`internal/provider/secret_resource.go:74-89`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/secret_resource.go#L74-L89) |
| `contabo_instance.product_id` changed | shown as an update, nothing is sent, the difference comes back at every plan | cancels the server and orders another, with a warning | both but different | official [`contabo/resource_instance.go:389-436`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L389-L436); `runs/TestCmpServer_*.txt`; official issue #56 |
| `contabo_instance.region` changed | never read from Contabo and never sent, so the state takes the new value and nothing moves | refused in the plan; `contabo_instance_region_change` requests a move | both but different | official [`contabo/resource_instance.go:537-610`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L537-L610); [`internal/provider/instance_resource.go:332-337`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L332-L337) |
| `contabo_instance.period`, `license` changed | same as `region` | cancels and orders again, with a warning | both but different | official [`contabo/resource_instance.go:389-436`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L389-L436); [`internal/provider/instance_resource.go:294-316`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L294-L316) |
| `contabo_instance.period` values | any number is passed on | 1, 12 or 24 | both but different | official [`contabo/resource_instance.go:329-331`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L329-L331); [`internal/provider/instance_resource.go:179-181`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L179-L181) |
| `contabo_instance.add_ons` | can be written but is never sent | read-only; add-ons are ordered with `private_networking_add_on`, `backup_add_on`, `additional_ips_add_on`, `custom_image_add_on`, `extra_storage_add_on`, `other_add_ons` | both but different | official [`contabo/resource_instance.go:183-204, 286-335`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L183-L204) (no use in the request); [`internal/provider/instance_resource.go:192-210, 588-616`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L192-L210) |
| `contabo_instance.cancel_date` | can be written but is never sent | read-only | both but different | official [`contabo/resource_instance.go:168-172, 524-527`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L168-L172) |
| Adopting an existing server | `existing_instance_id`; reinstalls the server if `image_id`, `ssh_keys`, `root_password`, `user_data` or `default_user` is configured, even with the image it already has | `import`; values Contabo does not report are taken over without installing | both but different | official [`contabo/resource_instance.go:278-284, 400-436`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L278-L284); `runs/TestCmpExisting_official.txt` shows the `PUT`; [`internal/provider/instance_resource.go:261-272`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L261-L272) |
| Start, stop | not offered | `power_state`, `stop_method` | only in ours | [`internal/provider/instance_resource.go:183-190`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L183-L190) |
| Unset `ssh_keys` and `root_password` in an order | sent as `null` and `0` | left out | both but different | official [`contabo/resource_instance.go:311-322`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L311-L322); `runs/TestCmpCreateDefaults_*.txt`. The description allows neither `null` nor says what `0` means. That the real API accepts this was not checked |
| Firewall and private network members | `instance_ids` on the network object | own resources `contabo_firewall_assignment`, `contabo_private_network_assignment` | both but different | official [`contabo/resource_firewall.go`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_firewall.go), `resource_private_networking.go:56-61`; the schemas |
| Changing firewall members | takes every server off, then puts all on again, so all are without the firewall for a moment | touches only the changed server | both but different | official [`contabo/resource_firewall.go:273-296`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_firewall.go#L273-L296); `runs/TestCmpFirewall_*.txt`, "add a second server" |
| Firewall rule without `action` or `status` | dropped without a message | `accept` and `active` by default | both but different | official [`contabo/resource_firewall.go:179, 416`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_firewall.go#L179); [`internal/provider/firewall_resource.go:146-162`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/firewall_resource.go#L146-L162) |
| Firewall rule with `drop` | accepted | refused; Contabo's own final drop rule is hidden | both but different | [`internal/provider/firewall_resource.go:153`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/firewall_resource.go#L153); [`internal/provider/firewall.go:71-80`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/firewall.go#L71-L80) |
| Plan after creating a firewall | the drop rule Contabo adds is shown for removal at every plan | empty | both but different | `runs/TestCmpFirewall_*.txt`, "plan again"; official issue #65 |
| Private networking add-on | ordered by itself for every server put into a network, tried up to 11 times | has to be asked for with `private_networking_add_on` | both but different | official [`contabo/resource_private_networking.go:195-208, 241-256, 389-403`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_private_networking.go#L195-L208); `runs/TestCmpPrivateNetwork_official.txt` |
| `contabo_private_network.region` changed | reported as done, nothing sent, comes back at every plan | makes a new network | both but different | `runs/TestCmpPrivateNetwork_official.txt`; [`internal/provider/private_network_resource.go:64-71`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/private_network_resource.go#L64-L71) |
| `contabo_object_storage.region` | a difference at every plan, because Contabo answers with "European Union" | none; a real change cancels and orders again | both but different | `runs/TestCmpDestroyStorage_*.txt`, "plan again"; [`internal/provider/object_storage_resource.go:82-88, 312-321`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/object_storage_resource.go#L82-L88) |
| Shrinking an object storage | sent to Contabo | refused in the plan | both but different | official [`contabo/resource_object_storage.go:217-221`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_object_storage.go#L217-L221); [`internal/provider/object_storage_resource.go:186-212`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/object_storage_resource.go#L186-L212) |
| `contabo_image.os_type`, `version` changed | reported as done, nothing sent, comes back at every plan | makes a new image | both but different | `runs/TestCmpImageGone_*.txt`; [`internal/provider/image_resource.go:91-104`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/image_resource.go#L91-L104) |
| `contabo_secret.type` changed | reported as done, nothing sent, comes back at every plan | makes a new secret | both but different | `runs/TestCmpSecretType_*.txt` |
| `contabo_secret.value` changed at Contabo | noticed, because the value is read back | not noticed | both but different | official [`contabo/resource_secrets.go:222`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_secrets.go#L222); [`internal/provider/secret_resource.go:113-120`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/secret_resource.go#L113-L120) |
| Updating a snapshot | the plugin crashes; the code would also write the name into the description | works | both but different | official [`contabo/resource_snapshot.go:135, 142`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_snapshot.go#L135); `runs/TestCmpSnapshot_*.txt` |
| Timeouts | 20 minutes from the SDK, not changeable | `timeouts` blocks | both but different | the schemas. The 20 minutes are the SDK's documented default, not observed |

### Faults of official data sources

| Item | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| `contabo_firewall` | cannot work: it looks up by `id`, which cannot be set, and calls `GET /v1/firewalls/` | by `id`; `contabo_firewalls` searches | both but different | official [`contabo/data_source_firewall.go:143`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/data_source_firewall.go#L143); `runs/TestCmpFirewallData.txt` |
| Snapshot | always fails with a type error | works | both but different | `runs/TestCmpSnapshot_*.txt` |
| `contabo_instance` of a server with an additional address | fails, "Invalid address to set" | works | both but different | official [`contabo/resource_instance.go:603-607`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L603-L607); `runs/TestCmpAdditionalIPs.txt` |
| `contabo_object_storage` by `display_name` | possible | only through the list `contabo_object_storages` | both but different | official [`contabo/data_source_object_storage.go:120-160`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/data_source_object_storage.go#L120-L160); appendix A |

## 2. Coverage of the API

Ours stores Contabo's description ([`api/contabo-v1.yaml`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/api/contabo-v1.yaml), 163 operations). The official client is generated at build time from `https://api.contabo.com/api-v1.yaml` and is not in its repository, so its calls were counted by operation name in its source.

| | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Operations called | 45 of 163 | 163 of 163 | both but different | appendix C; [`api/coverage.md`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/api/coverage.md), last line; the test `TestEveryOperationIsUsed` keeps it so |
| Noticing changes of the API | none | weekly comparison that opens an issue | only in ours | [`.github/workflows/api-watch.yml`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/.github/workflows/api-watch.yml) |
| Corrections where the API differs from its description | none | a list, applied to client and tests | only in ours | [`api/corrections.go`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/api/corrections.go) |

Areas the official provider does not call at all: DNS, domains and their contacts, users, roles, accounts, VIPs, server actions (start, stop, restart, shutdown, rescue, password reset), troubleshooting, and all 17 audit logs. Appendix C has the count for each area.

Neither can change the VNC password. The description has no operation for it, but an open pull request to the official repository (#64) says that the real API has `PATCH /v1/compute/instances/{id}/vnc`. Not checked.

## 3. Behaviour on the wire

| Item | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Credentials | arguments, or `CNTB_*` variables | arguments, `CONTABO_*` variables, then `~/.cntb.yaml` | both but different | official [`contabo/provider.go:23-58`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/provider.go#L23-L58); [`internal/provider/provider.go:104-146`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/provider.go#L104-L146) |
| Missing credentials | the error of the login server | an error that names what is missing | both but different | [`internal/provider/provider.go:147-152`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/provider.go#L147-L152) |
| Logins per start | one, plus one if no token is stored | one, when the first call needs it; none in a plan of only new objects | both but different | official [`contabo/provider.go:106-125`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/provider.go#L106-L125); `LOGIN` lines in `runs/` |
| Where the login is kept | on disk, in `~/.cache/contabo/terraform/token`, also after the run | in memory | both but different | official [`client/oauth2.go:115-127`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/client/oauth2.go#L115-L127) |
| Several provider blocks | share one global user id | independent | both but different | official [`contabo/provider.go:18, 118`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/provider.go#L18) |
| Token runs out during a run | refreshed; no new login once the refresh token has run out | new login 30 seconds before the end, and once after a 401 | both but different | official [`client/oauth2.go:53`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/client/oauth2.go#L53); [`internal/contabo/client.go:31-33, 202-208`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/client.go#L31-L33) |
| 429 | fails | up to 5 tries for any call | both but different | `runs/TestCmpRetry_*.txt`; [`internal/contabo/client.go:232-242`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/client.go#L232-L242) |
| `Retry-After` | ignored | followed, in seconds or as a date, up to 5 minutes; beyond that it fails at once (new since v0.1.0) | only in ours | [`internal/contabo/client.go:300-339`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/client.go#L300-L339) |
| 502, 503, 504, broken connection | fails | repeated for reads, and for `PUT` and `DELETE` that are safe to repeat; never for `POST` and `PATCH` | both but different | [`internal/contabo/client.go:246-270`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/client.go#L246-L270). The list of safe `PUT`s is new since v0.1.0 |
| 500 | fails | repeated for `GET` only (new since v0.1.0) | both but different | [`internal/contabo/client.go:238-239`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/client.go#L238-L239) |
| Exceptions in the official one | the add-on call for private networks is repeated up to 10 times after any error, which is a paid order | none | only in the official one | official [`contabo/resource_private_networking.go:389-403`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_private_networking.go#L389-L403) |
| Pause between tries | 1 second, in that one place | 1 to 30 seconds, growing, with a random part | both but different | [`internal/contabo/client.go:290-298`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/client.go#L290-L298) |
| Request timeout | none on the HTTP client; many calls use a context that cannot be cancelled | none per request; each call ends with its operation's time limit or Ctrl-C | both but different | official [`client/oauth2.go:25, 53`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/client/oauth2.go#L25), `context.Background()` in the resources; [`internal/contabo/client.go:158-223`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/client.go#L158-L223) |
| Success | any status below 300, as the generated client decides | any 2xx; another 2xx than documented is logged (new since v0.1.0) | both but different | generated by openapi-generator v5.2.1 (official [`Makefile`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/Makefile)), not in the repository, so not read; [`internal/contabo/answers.go`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/answers.go) |
| Redirects | Go's default: a change redirected with 301 or 302 becomes a `GET` | 307 and 308 repeat the change, 303 fetches the result, 301 and 302 are errors for changes (new since v0.1.0) | both but different | no `CheckRedirect` in the official repository; [`internal/contabo/client.go:121-125`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/client.go#L121-L125), [`README.md`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/README.md) |
| Request id | a random one per call, never shown | one per call for all its tries, shown in every error | both but different | `XRequestId(uuid.NewV4()…)` throughout official [`contabo`](https://github.com/contabo/terraform-provider-contabo/tree/v0.1.44/contabo); [`internal/contabo/errors.go:23-44`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/errors.go#L23-L44) |
| Trace id | the fixed text `contabo_terraform_provider` | a random id per run | both but different | official [`client/client.go:14`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/client/client.go#L14); [`internal/contabo/client.go:100, 137-140`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/client.go#L100) |
| User agent | the generator's default | names the provider and its version | both but different | nothing set in official [`client`](https://github.com/contabo/terraform-provider-contabo/tree/v0.1.44/client); [`internal/provider/provider.go:154`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/provider.go#L154) |
| Lists | the only list call reads the first page | all pages | both but different | official [`contabo/data_source_object_storage.go:142`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/data_source_object_storage.go#L142); [`internal/contabo/pages.go`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/contabo/pages.go) |
| Rate limiting of its own | none | none | none | – |
| Error text | "API error, status code: 0" when the body is not Contabo's JSON; the cause is lost when there was no answer | method, path, status, reason, request id | both but different | official [`contabo/handleErrors.go:18-54`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/handleErrors.go#L18-L54); `runs/TestCmpLostOrder_official.txt` |

## 4. Behaviour on failure

| Situation | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Contabo refuses a reinstallation or a rename | the apply succeeds and the new `user_data` or name is recorded; after a refused `user_data` the next plan is empty, so nothing ever shows it | the apply fails, the state keeps the old values | both but different | the results of both calls are dropped: official [`contabo/resource_instance.go:380-385`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L380-L385); `runs/TestCmpRefusedReinstall_*.txt` |
| The answer to an **order of a server** is lost | the apply fails and nothing is recorded; the next apply orders a second server | sent once with a known request id. For about a minute ours looks for that id in Contabo's audit log and goes on if it is there. If not, the apply fails and the state keeps an entry without an id; plans fail until the user imports the server or sets `CONTABO_ORDER_AGAIN` (new since v0.1.0) | both but different | official [`contabo/resource_instance.go:337-349`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L337-L349); `runs/TestCmpLostOrder_*.txt` shows two orders against one; [`internal/provider/instance_order.go`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_order.go) |
| The answer to a **reinstallation** is lost | the apply succeeds and records the values, whether or not Contabo carried it out | looks for the status `installing`, the new image or the audit log entry. If it finds none, the apply fails and the call is noted in private state. The next plan looks again; it sends the call again only when the image was to change and the old one is still there after 15 minutes. Otherwise the plan fails until the user imports the server or sets `CONTABO_INSTALL_AGAIN` (new since v0.1.0) | both but different | official [`contabo/resource_instance.go:383-386`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L383-L386); `runs/TestCmpLostReinstall_*.txt`; [`internal/provider/instance_reinstall.go`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_reinstall.go) |
| The answer to an order of an object storage, private network or domain is lost | nothing recorded; the next apply orders again | the error says to look in the customer panel first; the next apply orders again. A domain whose order got a redirect as answer is recorded with a warning | both but different | [`README.md`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/README.md), "When the answer to a call is lost"; [`internal/provider/object_storage_resource.go:244-251`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/object_storage_resource.go#L244-L251) |
| Firewall or private network made, putting a server on it fails | the object exists at Contabo but not in the state | the object is in the state; only the assignment is missing | both but different | the id is saved after the loop: official [`contabo/resource_firewall.go:215-227`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_firewall.go#L215-L227), `resource_private_networking.go:195-209`; `runs/TestCmpFirewallRefusedAssignment_*.txt` |
| A server does not finish installing in time | id is saved, the server is marked for replacement | same, and the error explains `tofu untaint` | both but different | official [`contabo/resource_instance.go:349-351`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L349-L351); [`internal/provider/instance_resource.go:538-564`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L538-L564) |
| An installation ends in the status `error` | counts as finished | the apply fails with Contabo's message | both but different | official [`contabo/resource_instance.go:690-697`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L690-L697); [`internal/provider/instance_resource.go:648-654`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L648-L654) |
| Refresh while a server is installing | the plan waits, without a limit shown | reads once | both but different | official [`contabo/resource_instance.go:354-371, 673-698`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L354-L371) |
| Object deleted elsewhere | the plan fails with 404 | planned to be created again | both but different | no 404 handling in the official repository; `runs/TestCmpGone_*.txt` |
| Image deleted elsewhere | the plugin crashes | planned to be created again | both but different | official [`contabo/resource_image.go:158-161`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_image.go#L158-L161); `runs/TestCmpImageGone_*.txt` |
| Object already gone at destroy | fails | counts as done | both but different | [`internal/provider/tag_resource.go`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/tag_resource.go) and the other `Delete` functions |
| Download of an image fails | the apply fails with a fixed text; every later plan fails as well | the apply fails with Contabo's message | both but different | official [`contabo/resource_image.go:156-160, 294-296`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_image.go#L156-L160); [`internal/provider/image_resource.go:187-208`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/image_resource.go#L187-L208). The official side was read, not run |
| Other values of a reinstallation | only the changed ones are sent. Changing `image_id` drops `user_data`, `ssh_keys` and `root_password` | all are sent | both but different | official [`contabo/resource_instance.go:458-498`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L458-L498); `runs/TestCmpServer_*.txt`, "change image only"; official issue #49 |
| A follow-up of that | the lost `ssh_keys` show as a difference, and the next apply, meant for something else, installs the server a second time | does not happen | only in the official one | `runs/TestCmpServer_official.txt`, "change product". This rests on the stand-in dropping keys that were not sent |

Whether the audit log names an order placed through the API was never seen. [`README.md`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/README.md) says so. Ours therefore takes an entry as proof and a missing one as open.

## 5. Destructive and billed actions

| Action | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Destroying a server | **fails, nothing is sent**, the server stays in the state and keeps running | cancels to the end of the term | both but different | `runs/TestCmpDestroyServerLog.txt` and `runs/TestCmpServer_*.txt`: no cancel call under CALLS |
| Destroying an object storage | **fails, nothing is sent** | cancels | both but different | `runs/TestCmpDestroyStorage_*.txt` |
| Cancelling something already cancelled | not handled | counts as done | both but different | [`internal/provider/instance_resource.go:868-872`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L868-L872), `object_storage_resource.go:428-436` |
| Changes that install a server again | `image_id`, `ssh_keys`, `root_password`, `user_data`, `default_user` | the same and `application_id` | both but different | official [`contabo/resource_instance.go:400-436`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L400-L436); [`internal/provider/instance_resource.go:287-291`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L287-L291) |
| Changes that cancel and order again | none | `product_id`, `license`, `period`, add-ons that can only be ordered with a server; for object storage `region` | only in ours | [`internal/provider/instance_resource.go:293-316`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L293-L316) |
| Warning in the plan | none; attribute descriptions say "CAUTION" | a warning for each reinstallation and each replacement | only in ours | [`internal/provider/instance_resource.go:380-409`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L380-L409); `runs/TestCmpServer_ours.txt` |
| `prevent_destroy` recommended | no | yes, in the descriptions and the migration guide | only in ours | search for `prevent_destroy` in official [`docs`](https://github.com/contabo/terraform-provider-contabo/tree/v0.1.44/docs): nothing |
| Says that creating is billed | in the README and one example | on the pages of servers, object storages and domains | both but different | official [`README.md`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/README.md); [`docs/resources/instance.md`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/docs/resources/instance.md) |

**Why the official destroy fails.** Contabo's description makes a request body mandatory for both cancel calls. The generated client therefore refuses to send the call without one ("cancelInstanceRequest is required and must be specified", found in the released binary), and the provider gives none (official [`contabo/resource_instance.go:524-527`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_instance.go#L524-L527), `resource_object_storage.go:297-300`). Of the released binaries looked at, 0.1.26 and 0.1.28 lack this check; 0.1.29, 0.1.30, 0.1.32, 0.1.40, 0.1.42, 0.1.43 and 0.1.44 have it. Only 0.1.44 was run. No issue in the official repository reports it and no open pull request names it. The code of #62, and of #64 which contains it, would nevertheless cure it for servers, because it sends the cancellation itself with the body `{}`. No open pull request changes the cancellation of object storages (search of all eleven diffs).

## 6. Import and migration

| Object | Official | Ours | Difference |
| --- | --- | --- | --- |
| Server, image, secret, tag, private network, object storage, firewall | `<id>` | `<id>` | none in the id |
| Snapshot | accepts `<id>` but always fails, because it asks for server 0 | `<instance id>/<snapshot id>` | both but different |
| Tag assignment | `<tag id>_<type>_<resource id>` | `<tag id>/<type>/<resource id>` | both but different |
| Bucket | no import | no such resource | – |
| The other 16 importable resources of ours | – | see appendix B | only in ours |

Evidence: the `Importer` entries in `contabo/resource_*.go` of the official provider; `runs/TestCmpSnapshotImport.txt`; appendix B. In ours 25 of the 38 resources can be imported (those whose page in [`docs/resources`](https://github.com/ezintz/terraform-provider-contabo/tree/04c09da/docs/resources) has an Import section). The other 13 are commands that run once, such as a restart or a password reset. A malformed id gets an error with an example.

- **State:** not compatible. Ours refuses the state of the official provider with "Unable to Read Previously Saved State", also after `tofu state replace-provider` ([`internal/provider/migration_test.go`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/migration_test.go), `TestMigrationFromContabosProvider`).
- **Guide:** [`docs/guides/migration.md`](../docs/guides/migration.md) (new since v0.1.0) describes the way over: forget the objects, import them, check the plan. Tests take its steps, one of them beginning with the released official provider 0.1.44, on OpenTofu 1.11.0, 1.12.15 and 1.13.13 ([`.github/workflows/ci.yml`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/.github/workflows/ci.yml), job `migration`). The official provider has no such guide. Section 13 says what remains open.

## 7. Technology

| Item | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Framework | terraform-plugin-sdk v2.12.0 of March 2022 | terraform-plugin-framework v1.19.0 of March 2026 | both but different | the `go.mod` files |
| Plugin protocol | 5 | 6 | both but different | official [`terraform-registry-manifest.json`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/terraform-registry-manifest.json); [`registry-manifest.json`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/registry-manifest.json) |
| Runs with | Terraform and OpenTofu | OpenTofu 1.11 and later; Terraform is neither tested nor supported | both but different | [`README.md`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/README.md) |
| Go | 1.23 in `go.mod`; v0.1.44 was built with 1.25.8 | 1.27.5 | both but different | `go version -m` on the binary |
| API client | openapi-generator v5.2.1, generated in the release job from the live description, not in the repository | oapi-codegen v2.9.0, committed, generated from a stored description | both but different | official [`Makefile`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/Makefile), official [`.gitignore`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/.gitignore); [`Makefile`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/Makefile), [`api/oapi-codegen.yaml`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/api/oapi-codegen.yaml) |
| Building from the repository alone | not possible; needs Docker and Contabo's site | `go build` | both but different | official [`go.mod`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/go.mod) last line; done here for ours |
| Old dependencies | `satori/go.uuid` (2018), `hprose-go` (2016), `mitchellh/go-homedir` (2019), `golang-jwt/jwt` v3 (2021), `x/oauth2` (2021), `grpc` 1.45.0 (2022) | all raised before v0.1.0 | both but different | `go list -m -json` for each |
| Unused code | the package `contabo/oauth2Client` | none noticed | only in the official one | no file imports it |

## 8. Tests and CI

| Item | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Test functions | 10 | 224 (147 at v0.1.0) | both but different | count of `func Test` in `_test.go` files |
| Without a real account | 2, which check only that the schema is valid; the other 8 need credentials and order servers | all | both but different | official [`contabo/provider_test.go`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/provider_test.go); official [`README.md`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/README.md), "will usually cost money" |
| Stand-in for the API | none | yes; checks every request and answer against the description | only in ours | [`internal/fakeapi/`](https://github.com/ezintz/terraform-provider-contabo/tree/04c09da/internal/fakeapi) |
| CI on commits and pull requests | none | tests on OpenTofu 1.11.0, 1.12.15 and 1.13.13, lint, vulnerability scan, upgrade test, migration test, trial release | only in ours | official [`.github/workflows`](https://github.com/contabo/terraform-provider-contabo/tree/v0.1.44/.github/workflows) has only `release.yaml`; [`.github/workflows/ci.yml`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/.github/workflows/ci.yml) |
| Tests before a release | none | all of CI on the tagged commit (new since v0.1.0) | only in ours | the two release workflows |
| Upgrade test | none | from v0.1.0 for all 38 resources (new since v0.1.0) | only in ours | [`internal/provider/upgrade_test.go`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/upgrade_test.go) |
| Lint | none | golangci-lint 2.16.0 | only in ours | [`.golangci.yml`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/.golangci.yml) |
| CodeQL | none seen | on, set up in GitHub and not in a file | only in ours | `gh workflow list`; the settings of the official repository are not readable |
| Dependency updates | none | Dependabot, weekly | only in ours | [`.github/dependabot.yml`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/.github/dependabot.yml) |

The last CI run of ours on `04c09da` passed (2026-12-24).

**Tried against a real account.** Ours: all reading data sources; imports of servers, an image, a firewall with servers, a DNS zone, an object storage, reverse DNS names, a role and a user; changes to tags, secrets, an unassigned firewall, roles and a `TXT` record. Never tried: everything that orders or cancels, and writing domains, users, reverse DNS names and other types of DNS records. The official provider is in use by many, and its acceptance tests are meant for the real API; no results of them are published.

## 9. Release and supply chain

| Item | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Build tool | GoReleaser, newest v2 | GoReleaser v2.20.7 | both but different | the release workflows |
| What is built | the tag, after `go mod tidy` has changed `go.mod`, with a client from the live description. The binary says `v0.1.44+dirty` and has `x/net` 0.47.0, which is not what `go.mod` names | the tagged commit; the release stops if `go.mod` is not tidy (new since v0.1.0) | both but different | official [`.goreleaser.yml:3-6`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/.goreleaser.yml#L3-L6); `go version -m`; [`.goreleaser.yml`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/.goreleaser.yml) |
| Checksums and GPG signature | yes | yes | none | files of both releases |
| Signature checked at `tofu init` | no; the OpenTofu registry has no key of the provider ("Signature validation was skipped") | yes, the registry has the key | both but different | output of `tofu init`; `signing_keys` in the registry's answer for both |
| Provenance, SBOM | none | none | none | release files; nothing in either configuration |
| Actions pinned to a commit | no (`@v3`, `@v5`, `@v6`) | yes (new since v0.1.0) | both but different | the workflows |
| Platforms | 13 | 13 | none | release files |
| Registries | Terraform and OpenTofu | OpenTofu only | both but different | `registry.terraform.io` answers 404 for ours |
| Release notes | empty | list of commits for v0.1.0, a written text from v0.2.0 on | both but different | the releases; `release-notes/` of this repository |

Two contributors report that the client no longer compiles when generated from the present description (official pull requests #57 and #59), so the next official release would fail. The cause they name, an operation with two tags, is in ours' stored copy of the description (`retrieveAvailableInstanceProducts`). The generation itself was not tried.

## 10. Documentation

| Item | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Pages | one per object, each twice under two names (`instance.md`, `contabo_instance.md`), with diverging examples | one per object, 116, plus index and guide | both but different | `ls docs` in both |
| Guides | custom image, environment variables | migration from the official provider | both but different | `docs/guides` |
| Kept in step with the code | by hand | CI fails when they differ | both but different | [`.github/workflows/ci.yml`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/.github/workflows/ci.yml) |
| Import described | on no page | on each importable resource | both but different | search for "Import" in official [`docs`](https://github.com/contabo/terraform-provider-contabo/tree/v0.1.44/docs): nothing |
| Secrets, tags and other objects tried or untried | not said | said in the README | only in ours | [`README.md`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/README.md) |

Mismatches in the official documentation:

- The guide on custom images declares `data "contabo_image" "debian_11"` but uses `contabo_image.debian_11.id`, which does not exist (official [`docs/guides/custom_instance.md`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/docs/guides/custom_instance.md)).
- The guide on environment variables sets the arguments as well, which then win (official [`docs/guides/use_environment_variables.md`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/docs/guides/use_environment_variables.md)).
- `cancel_date` and `add_ons` are documented as settings but have no effect (section 1).

Checked in ours and found right: 38, 76 and 2 objects, 163 operations, and the statement that the configuration and state of the two do not work with each other.

## 11. Project health and licence

| Item | Official | Ours | Difference | Evidence |
| --- | --- | --- | --- | --- |
| Licence | MIT, "Copyright 2022 Contabo GmbH" | Mozilla Public License 2.0 | both but different | the `LICENSE` files. GitHub detects both (`gh repo view --json licenseInfo`) |
| Commits | 64 since April 2022; 5 in 2026 | 122 since 2026-12-23 | both but different | `git log` |
| Stars, downloads | 93 stars; 245,354 downloads in the Terraform registry | 0 stars | both but different | `gh repo view`; registry |
| Open issues | 13 | 0 | both but different | the repository on 2026-12-25 |
| Open pull requests | 11 | 0 | both but different | the same |
| Last merged pull request of an outsider | October 2023 (#26) | – | – | the same |

### Open issues of the official repository that ours answers

| Issue | Subject | In ours |
| --- | --- | --- |
| #41 | reverse DNS | `contabo_ptr_record` |
| #45, #49 | a reinstallation resets `default_user` and drops `user_data` | all values are sent |
| #52, #65 | firewall differences that never go away, a crash | see section 1. The rule without a source that #65 wants to declare is refused in ours, because it is a drop rule |
| #54 | list of servers | `contabo_instances` |
| #56 | `product_id` changes nothing; crash on creating a firewall | replaced with a warning. The crash was not reproduced here |
| #38 | an adopted server cannot be destroyed | `tofu state rm`, or `removed` blocks, leave the server alone; ours has no setting for it |
| #34 | import of object storages | works |
| #51 | switch VNC off | not in ours either |

### Open pull requests that overlap

**A pull request from ours would meet others that already offer much of the same.** All are unmerged. Ten were opened between 2026-10-09 and 2026-11-23, #47 on 2024-12-30.

| Pull request | Offers |
| --- | --- |
| #59 | DNS zones, records, reverse DNS, tested against the real API |
| #60 | changes to the login, clear errors |
| #61 | firewall fixes, unit tests with a stand-in |
| #62 | server fixes: errors reported, reinstallation keeps values, add-ons, `contabo_instances`, `cancel_on_destroy` |
| #63 | import of object storages, objects deleted elsewhere, image crash |
| #64 | VIPs, reinstallation, VNC password, roles, users, account data sources |
| #66 | `private_network_ids` on the server |
| #67 | repeats after 429 and 5xx |
| #57, #58 | client generation; import of buckets |
| #47 | `default_user` on reinstallation |

Three things follow for a pull request of our own. The code cannot be moved over as it is, because ours uses another framework, protocol, client, attribute names and state. MPL-2.0 code cannot simply go into an MIT project; the copyright holder would have to offer it under MIT. And of the failing cancellation in section 5, the part about object storages is in none of them; the part about servers is cured by #62 without being named.

## 12. What the official provider has and ours lacks

| Item | Consequence for a user of ours | Evidence |
| --- | --- | --- |
| **S3 buckets**: create, delete, share publicly, read | needs an S3 tool, or the official provider beside ours; the migration guide describes both | official [`contabo/resource_object_storage_bucket.go`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_object_storage_bucket.go) |
| **Terraform**, and OpenTofu before 1.11 | cannot be used | section 7 |
| Terraform registry | not found there | section 9 |
| Firewall rules with `action = "drop"` | refused, and an existing drop rule that names a port or protocol shows as a rule to remove. Contabo's description lists `drop` as a value but says "Currently only `accept` is supported" | [`internal/provider/firewall.go:78-80`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/firewall.go#L78-L80), `firewall_resource.go:153` |
| `instance_ids` as one list | one assignment resource for each server | section 1 |
| Private networking add-on ordered by itself | must be asked for | section 1 |
| `CNTB_*` variables and the argument names | must be renamed | section 3 |
| Single addresses without a length in firewall rules | `203.0.113.7/32` has to be written | [`internal/provider/firewall_resource.go:426-449`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/firewall_resource.go#L426-L449) |
| `period` 3 and 6 | refused | section 1 |
| Drift of a secret's value | not noticed | section 1 |
| Object storage by name as a single data source | through the list | section 1 |
| `user_data` and `license` on the server data source | missing; the official one never fills them | appendix A |
| Published by Contabo, used for years against the real API | ours has never ordered or cancelled anything for real | section 8 |

**A report that does not hold for ours.** Official pull request #61 says that the real API sends the `instances` of a firewall as text instead of a list, and that every firewall with a server is therefore unreadable in the official provider. Ours could not read such an answer either: `runs/TestCmpFirewall_ours.txt`, last step, imitates it and ends in an error. But on a real account a firewall with servers was imported with v0.1.0 of ours and planned without a difference, so the API sent the list that its description promises. Whether it ever answered otherwise is not known. Official pull request #62 reports server statuses missing from the description, which was not looked into.

Gaps in both: VNC password, provenance and SBOM, a look-up of lost orders of object storages, private networks and domains.

## 13. Migration guide

[`docs/guides/migration.md`](../docs/guides/migration.md) leads from `contabo/contabo` 0.1.44 to `ezintz/contabo` 0.2.0 by forgetting and importing the objects. It covers all resources, data sources, provider arguments and environment variables of the official provider, with a table of every attribute that differs.

These differences between the two providers can cost money, data or a closed port during the move. The guide warns of each:

| Difference | What happens | Evidence |
| --- | --- | --- |
| The official provider orders the private networking add-on by itself | Without `private_networking_add_on = true` at the import, adding it later sends another order | `runs/TestGuideImports.txt`, last step; `TestMigrationOrdersTheAddOnOnce` |
| The official provider leaves out a firewall rule without `action` or `status`; in ours it is accepted and active | The first apply opens the port | `runs/TestGuideImports.txt`, "import"; `TestMigrationFirewallRules` |
| The official provider installs a server again without a warning in the plan | Settling a difference by applying it can erase a disk | section 4; `contabosProviderTraps` in the migration tests |
| The official provider cannot cancel a server or an object storage, ours can | A `destroy` that had no effect so far has one | section 5; `TestMigrationCancelsAfterwards` |
| The official provider records a refused reinstallation as done | `user_data` and `root_password` in the state may not be what the server has; neither provider can see that | section 4 |

Tests take the steps 1 to 8 in order and "Going back", with the commands as the guide shows them, and check its tables: every argument called refused or gone is an error, and every renamed attribute of the data sources can be read.

What remains open:

- No step was taken on a real account except the import, and that with v0.1.0 of ours and not after the official provider.
- Whether Contabo refuses or bills an add-on ordered a second time is not known. The official provider goes on when the answer is a conflict (official [`contabo/resource_private_networking.go:198-203`](https://github.com/contabo/terraform-provider-contabo/blob/v0.1.44/contabo/resource_private_networking.go#L198-L203)), which suggests a refusal.
- Resources with `count` or `for_each`, resources in modules, and a state kept elsewhere than in a local file were not tried.
- For a bucket left with the official provider, the tests use a tag, because the stand-in has no S3 service.
- Not tried with the official provider: servers with further addresses, IPv6 addresses without a length in a firewall rule, and `existing_instance_id`.
- The tests name version 0.1.44. Nothing reports a newer official release.

## 14. What could not be verified

- What the real API does in any of the situations above, beyond what the README and the pull requests of ours report from a real account.
- The generated client of the official provider was not read, only observed through the released binary.
- The crash on creating a firewall in official issue #56 was not reproduced.
- The failed image download in the official provider (section 4) was read from the code, not run.
- Repository settings of the official project, such as Dependabot alerts, are not readable from outside.
- Whether Contabo refuses or bills an add-on ordered a second time.
- Issue #36, which official pull request #62 says it fixes, no longer exists.


---

# Appendix A: every schema difference

Generated by `scripts/schema_diff.py` from the two schemas. An object that only one provider has is listed with all its attributes.

### Provider block

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `api` | string, optional | absent | only in the official one |
| `api_password` | absent | string, optional, **sensitive** | only in ours |
| `api_url` | absent | string, optional | only in ours |
| `api_user` | absent | string, optional | only in ours |
| `client_id` | absent | string, optional | only in ours |
| `client_secret` | absent | string, optional, **sensitive** | only in ours |
| `oauth2_client_id` | string, optional | absent | only in the official one |
| `oauth2_client_secret` | string, optional | absent | only in the official one |
| `oauth2_pass` | string, optional | absent | only in the official one |
| `oauth2_token_url` | string, optional | absent | only in the official one |
| `oauth2_user` | string, optional | absent | only in the official one |
| `token_url` | absent | string, optional | only in ours |

Same type and mode in both: none.

### Resource `contabo_firewall`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `created_date` | string, optional+computed | string, computed | both but different |
| `customer_id` | absent | string, computed | only in ours |
| `description` | string, optional | string, optional+computed | both but different |
| `instance_ids` | set(number), optional | absent | only in the official one |
| `instances_status` | block list, optional | absent | only in the official one |
| `instances_status.error_message` | string, optional+computed | absent | only in the official one |
| `instances_status.instance_id` | number, computed | absent | only in the official one |
| `instances_status.status` | string, computed | absent | only in the official one |
| `rules` | block list, optional | object, required | both but different |
| `rules.inbound` | block list, optional | list(object), required | both but different |
| `rules.inbound.dest_ports` | set(string), optional | list(string), optional+computed | both but different |
| `rules.inbound.display_name` | absent | string, optional+computed | only in ours |
| `rules.inbound.protocol` | string, optional+computed | string, required | both but different |
| `rules.inbound.src_cidr` | block list, optional | object, optional+computed | both but different |
| `rules.inbound.src_cidr.ipv4` | set(string), optional | list(string), optional+computed | both but different |
| `rules.inbound.src_cidr.ipv6` | set(string), optional | list(string), optional+computed | both but different |
| `rules.inbound.status` | string, optional | string, optional+computed | both but different |
| `status` | string, required | string, optional+computed | both but different |
| `tenant_id` | absent | string, computed | only in ours |
| `timeouts` | absent | block single, optional | only in ours |
| `timeouts.update` | absent | string, optional | only in ours |
| `updated_date` | absent | string, computed | only in ours |

Same type and mode in both: `id`, `name`, `rules.inbound.action`.

### Resource `contabo_image`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `customer_id` | absent | string, computed | only in ours |
| `description` | string, required | string, optional+computed | both but different |
| `gpu` | absent | bool, computed | only in ours |
| `image_url` | string, required | absent | only in the official one |
| `last_modified_date` | absent | string, computed | only in ours |
| `last_updated` | string, computed | absent | only in the official one |
| `size_mb` | absent | number, computed | only in ours |
| `tenant_id` | absent | string, computed | only in ours |
| `timeouts` | absent | block single, optional | only in ours |
| `timeouts.create` | absent | string, optional | only in ours |
| `url` | absent | string, required | only in ours |

Same type and mode in both: `creation_date`, `error_message`, `format`, `id`, `name`, `os_type`, `standard_image`, `status`, `uploaded_size_mb`, `version`.

### Resource `contabo_instance`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `add_ons` | block list, optional | list(object), computed | both but different |
| `add_ons.id` | string, optional+computed | number, computed | both but different |
| `add_ons.quantity` | number, optional+computed | number, computed | both but different |
| `additional_ips` | list(object{v4:list(object{gateway:string, ip:string, netmask_cidr:number})}), computed | list(object), computed | both but different |
| `additional_ips.v4` | absent | object, computed | only in ours |
| `additional_ips.v4.gateway` | absent | string, computed | only in ours |
| `additional_ips.v4.ip` | absent | string, computed | only in ours |
| `additional_ips.v4.netmask_cidr` | absent | number, computed | only in ours |
| `additional_ips_add_on` | absent | bool, optional | only in ours |
| `application_id` | absent | string, optional+computed | only in ours |
| `backup_add_on` | absent | bool, optional | only in ours |
| `cancel_date` | string, optional | string, computed | both but different |
| `custom_image_add_on` | absent | bool, optional | only in ours |
| `customer_id` | absent | string, computed | only in ours |
| `data_center` | absent | string, computed | only in ours |
| `existing_instance_id` | string, optional+computed | absent | only in the official one |
| `extra_storage_add_on` | absent | object, optional | only in ours |
| `extra_storage_add_on.nvme` | absent | list(string), optional | only in ours |
| `extra_storage_add_on.ssd` | absent | list(string), optional | only in ours |
| `gpu_model` | absent | string, computed | only in ours |
| `gpu_vendor` | absent | string, computed | only in ours |
| `id` | string, computed | number, computed | both but different |
| `ip_config` | list(object{v4:list(object{gateway:string, ip:string, netmask_cidr:number}), v6:list(object{gateway:string, ip:string, netmask_cidr:number})}), computed | object, computed | both but different |
| `ip_config.v4` | absent | object, computed | only in ours |
| `ip_config.v4.gateway` | absent | string, computed | only in ours |
| `ip_config.v4.ip` | absent | string, computed | only in ours |
| `ip_config.v4.netmask_cidr` | absent | number, computed | only in ours |
| `ip_config.v6` | absent | object, computed | only in ours |
| `ip_config.v6.gateway` | absent | string, computed | only in ours |
| `ip_config.v6.ip` | absent | string, computed | only in ours |
| `ip_config.v6.netmask_cidr` | absent | number, computed | only in ours |
| `last_updated` | string, computed | absent | only in the official one |
| `license` | string, optional+computed | string, optional | both but different |
| `other_add_ons` | absent | set(object), optional | only in ours |
| `other_add_ons.id` | absent | number, required | only in ours |
| `other_add_ons.quantity` | absent | number, required | only in ours |
| `period` | number, optional+computed | number, optional | both but different |
| `power_state` | absent | string, optional+computed | only in ours |
| `private_networking_add_on` | absent | bool, optional | only in ours |
| `product_name` | absent | string, computed | only in ours |
| `region_name` | absent | string, computed | only in ours |
| `ssh_keys` | list(number), optional+computed | set(number), optional+computed | both but different |
| `stop_method` | absent | string, optional+computed | only in ours |
| `tenant_id` | absent | string, computed | only in ours |
| `timeouts` | absent | block single, optional | only in ours |
| `timeouts.create` | absent | string, optional | only in ours |
| `timeouts.update` | absent | string, optional | only in ours |
| `user_data` | string, optional | string, optional, **sensitive** | both but different |
| `v_host_name` | absent | string, computed | only in ours |
| `v_host_number` | absent | number, computed | only in ours |

Same type and mode in both: `cpu_cores`, `created_date`, `default_user`, `disk_mb`, `display_name`, `error_message`, `image_id`, `mac_address`, `name`, `os_type`, `product_id`, `product_type`, `ram_mb`, `region`, `root_password`, `status`, `v_host_id`.

### Resource `contabo_instance_snapshot` (ours: `contabo_snapshot`)

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `created_date` | string, optional+computed | string, computed | both but different |
| `customer_id` | absent | string, computed | only in ours |
| `description` | string, optional | string, optional+computed | both but different |
| `id` | string, optional+computed | string, computed | both but different |
| `instance_id` | number, optional | number, required | both but different |
| `name` | string, optional | string, required | both but different |
| `tenant_id` | absent | string, computed | only in ours |

Same type and mode in both: `auto_delete_date`, `image_id`, `image_name`.

### Resource `contabo_object_storage`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `auto_scaling` | block list, optional | object, optional | both but different |
| `auto_scaling.error_message` | string, optional | absent | only in the official one |
| `auto_scaling.size_limit_tb` | number, optional | number, required | both but different |
| `auto_scaling.state` | string, optional | string, required | both but different |
| `auto_scaling_error_message` | absent | string, computed | only in ours |
| `current_purchased_space_tb` | absent | number, computed | only in ours |
| `region_name` | absent | string, computed | only in ours |
| `timeouts` | absent | block single, optional | only in ours |
| `timeouts.create` | absent | string, optional | only in ours |
| `timeouts.update` | absent | string, optional | only in ours |

Same type and mode in both: `cancel_date`, `created_date`, `customer_id`, `data_center`, `display_name`, `id`, `region`, `s3_tenant_id`, `s3_url`, `status`, `tenant_id`, `total_purchased_space_tb`.

### Resource `contabo_object_storage_bucket`: only in the official one

| Attribute | Type and mode |
| --- | --- |
| `creation_date` | string, computed |
| `id` | string, computed |
| `name` | string, required |
| `object_storage_id` | string, required |
| `public_sharing` | bool, optional |
| `public_sharing_link` | string, computed |

### Resource `contabo_private_network`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `created_date` | string, optional+computed | string, computed | both but different |
| `customer_id` | absent | string, computed | only in ours |
| `description` | string, optional | string, optional+computed | both but different |
| `id` | string, computed | number, computed | both but different |
| `instance_ids` | set(number), optional | absent | only in the official one |
| `instances` | list(object{display_name:string, error_message:string, instance_id:number, name:string, private_ip_config:list(object{v4:list(object{gateway:string, ip:string, netmask_cidr:number})}), status:string}), computed | absent | only in the official one |
| `name` | string, optional | string, required | both but different |
| `region` | string, optional | string, optional+computed | both but different |
| `region_name` | string, optional+computed | string, computed | both but different |
| `tenant_id` | absent | string, computed | only in ours |
| `updated_at` | string, optional+computed | absent | only in the official one |

Same type and mode in both: `available_ips`, `cidr`, `data_center`.

### Resource `contabo_secret`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `created_at` | string, optional+computed | string, computed | both but different |
| `customer_id` | absent | string, computed | only in ours |
| `id` | string, computed | number, computed | both but different |
| `tenant_id` | absent | string, computed | only in ours |
| `updated_at` | string, optional+computed | string, computed | both but different |
| `value` | string, required | string, optional, **sensitive** | both but different |
| `value_wo` | absent | string, optional, **sensitive, write_only** | only in ours |
| `value_wo_version` | absent | number, optional | only in ours |

Same type and mode in both: `name`, `type`.

### Resource `contabo_tag`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `customer_id` | absent | string, computed | only in ours |
| `description` | absent | string, optional+computed | only in ours |
| `id` | string, computed | number, computed | both but different |
| `tenant_id` | absent | string, computed | only in ours |

Same type and mode in both: `color`, `name`.

### Resource `contabo_tag_assignment`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `customer_id` | absent | string, computed | only in ours |
| `id` | string, computed | absent | only in the official one |
| `resource_id` | string, optional+computed | string, required | both but different |
| `resource_type` | string, optional+computed | string, required | both but different |
| `tag_id` | number, optional+computed | number, required | both but different |
| `tenant_id` | absent | string, computed | only in ours |

Same type and mode in both: `resource_name`, `tag_name`.

### Resource `contabo_account_default`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, required |
| `tenant_id` | string, required |
| `user_id` | string, computed |

### Resource `contabo_check`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `check_collection_id` | number, optional+computed |
| `check_template_id` | number, required |
| `created_date` | string, computed |
| `customer_id` | string, computed |
| `duration_ms` | number, computed |
| `id` | number, computed |
| `internal` | bool, computed |
| `internal_note` | string, computed |
| `modified_date` | string, computed |
| `name` | string, computed |
| `note` | string, computed |
| `object_id` | string, required |
| `object_type` | string, optional+computed |
| `remedy_templates` | list(object), computed |
| `remedy_templates.description` | string, computed |
| `remedy_templates.id` | number, computed |
| `remedy_templates.name` | string, computed |
| `status` | string, computed |
| `tenant_id` | string, computed |
| `timeouts` | block single, optional |
| `timeouts.create` | string, optional |
| `triggers` | map(string), optional |

### Resource `contabo_check_collection`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `check_collection_template_id` | number, required |
| `check_templates` | list(object), computed |
| `check_templates.check_id` | number, computed |
| `check_templates.check_template_id` | number, computed |
| `check_templates.ignore_errors` | bool, computed |
| `check_templates.parent_check_template_id` | number, computed |
| `check_templates.run_concurrent` | bool, computed |
| `checks` | list(object), computed |
| `checks.check_collection_id` | number, computed |
| `checks.check_template_id` | number, computed |
| `checks.created_date` | string, computed |
| `checks.customer_id` | string, computed |
| `checks.duration_ms` | number, computed |
| `checks.id` | number, computed |
| `checks.internal` | bool, computed |
| `checks.internal_note` | string, computed |
| `checks.modified_date` | string, computed |
| `checks.name` | string, computed |
| `checks.note` | string, computed |
| `checks.object_id` | string, computed |
| `checks.object_type` | string, computed |
| `checks.remedy_templates` | list(object), computed |
| `checks.remedy_templates.description` | string, computed |
| `checks.remedy_templates.id` | number, computed |
| `checks.remedy_templates.name` | string, computed |
| `checks.status` | string, computed |
| `checks.tenant_id` | string, computed |
| `created_date` | string, computed |
| `customer_id` | string, computed |
| `id` | number, computed |
| `internal` | bool, computed |
| `modified_date` | string, computed |
| `object_id` | string, required |
| `object_type` | string, optional+computed |
| `status` | string, computed |
| `tenant_id` | string, computed |
| `timeouts` | block single, optional |
| `timeouts.create` | string, optional |
| `triggers` | map(string), optional |

### Resource `contabo_dns_record`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `data` | string, required |
| `flag` | number, optional+computed |
| `id` | number, computed |
| `name` | string, optional |
| `port` | number, optional+computed |
| `prio` | number, optional+computed |
| `tag` | string, optional+computed |
| `tenant_id` | string, computed |
| `ttl` | number, optional+computed |
| `type` | string, required |
| `weight` | number, optional+computed |
| `zone_name` | string, required |

### Resource `contabo_dns_records`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `records` | map(object), required |
| `records.data` | string, required |
| `records.flag` | number, optional+computed |
| `records.id` | number, computed |
| `records.name` | string, optional |
| `records.port` | number, optional+computed |
| `records.prio` | number, optional+computed |
| `records.tag` | string, optional+computed |
| `records.ttl` | number, optional+computed |
| `records.type` | string, required |
| `records.weight` | number, optional+computed |
| `zone_name` | string, required |

### Resource `contabo_dns_zone`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `tenant_id` | string, computed |
| `zone_name` | string, required |

### Resource `contabo_domain`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `auth_code` | string, optional, **sensitive** |
| `auth_code_wo` | string, optional, **sensitive, write_only** |
| `cancel_date` | string, computed |
| `cancel_reason` | string, optional |
| `cancel_reason_text` | string, optional |
| `cancelled` | bool, optional+computed |
| `customer_id` | string, computed |
| `domain` | string, required |
| `domain_puny` | string, computed |
| `handles` | object, required |
| `handles.admin` | string, required |
| `handles.owner` | string, required |
| `handles.tech` | string, required |
| `handles.zone` | string, required |
| `locked` | bool, computed |
| `nameservers` | set(object), required |
| `nameservers.hostname` | string, required |
| `nameservers.ip_v4` | set(string), optional |
| `nameservers.ip_v6` | set(string), optional |
| `registration_date` | string, computed |
| `renewal_date` | string, computed |
| `requested_cancel_date` | string, optional |
| `resource_id` | string, optional |
| `resource_type` | string, optional |
| `sld` | string, computed |
| `status` | string, computed |
| `status_error_code` | string, computed |
| `status_error_message` | string, computed |
| `tenant_id` | string, computed |
| `termination_date` | string, computed |
| `timeouts` | block single, optional |
| `timeouts.create` | string, optional |
| `timeouts.update` | string, optional |
| `tld` | string, computed |
| `transfer_out_confirmation` | bool, computed |

### Resource `contabo_domain_auth_code`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `auth_code` | string, computed, **sensitive** |
| `auth_code_changed` | bool, computed |
| `auth_code_changed_date` | string, computed |
| `domain` | string, required |
| `triggers` | map(string), optional |

### Resource `contabo_domain_dnssec`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `dnssec_keys` | set(string), required |
| `domain` | string, required |

### Resource `contabo_domain_handle`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `address` | object, required |
| `address.city` | string, required |
| `address.country` | string, required |
| `address.region` | string, optional |
| `address.siret` | string, optional |
| `address.street` | string, required |
| `address.street_number` | string, required |
| `address.zip_code` | string, required |
| `alias` | string, optional |
| `birth_info` | object, optional |
| `birth_info.city` | string, optional |
| `birth_info.country` | string, optional |
| `birth_info.date` | string, optional |
| `birth_info.zip_code` | string, optional |
| `customer_id` | string, computed |
| `email` | string, required |
| `fax` | object, optional |
| `fax.number` | string, required |
| `fax.prefix` | string, required |
| `first_name` | string, required |
| `gender` | string, required |
| `handle_type` | string, required |
| `id` | string, computed |
| `is_default` | bool, optional+computed |
| `last_name` | string, required |
| `legal_status` | string, optional+computed |
| `nic_it_entity_type` | string, optional |
| `organization` | string, optional |
| `phone` | object, required |
| `phone.number` | string, required |
| `phone.prefix` | string, required |
| `pin` | string, optional, **sensitive** |
| `sidn_legal_form` | string, optional |
| `sidn_legal_form_reg_no` | string, optional |
| `tenant_id` | string, computed |

### Resource `contabo_domain_transfer_out`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `action` | string, required |
| `domain` | string, required |
| `triggers` | map(string), optional |

### Resource `contabo_firewall_assignment`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `firewall_id` | string, required |
| `instance_id` | number, required |
| `status` | string, computed |
| `timeouts` | block single, optional |
| `timeouts.create` | string, optional |
| `timeouts.delete` | string, optional |

### Resource `contabo_instance_password_reset`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `instance_id` | number, required |
| `root_password` | number, optional |
| `ssh_keys` | set(number), optional |
| `triggers` | map(string), optional |
| `user_data` | string, optional, **sensitive** |

### Resource `contabo_instance_region_change`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `instance_id` | number, required |
| `method` | string, required |
| `region` | string, required |
| `ticket_number` | number, computed |
| `triggers` | map(string), optional |

### Resource `contabo_instance_rescue`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `instance_id` | number, required |
| `root_password` | number, optional |
| `ssh_keys` | set(number), optional |
| `triggers` | map(string), optional |
| `user_data` | string, optional, **sensitive** |

### Resource `contabo_instance_restart`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `instance_id` | number, required |
| `triggers` | map(string), optional |

### Resource `contabo_object_storage_credential_regeneration`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `access_key` | string, computed, **sensitive** |
| `credential_id` | number, required |
| `object_storage_id` | string, required |
| `secret_key` | string, computed, **sensitive** |
| `triggers` | map(string), optional |
| `user_id` | string, required |

### Resource `contabo_private_network_assignment`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `instance_id` | number, required |
| `private_ips` | list(string), computed |
| `private_network_id` | number, required |
| `status` | string, computed |
| `timeouts` | block single, optional |
| `timeouts.create` | string, optional |
| `timeouts.delete` | string, optional |

### Resource `contabo_ptr_record`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `ip` | string, required |
| `ptr` | string, required |
| `tenant_id` | string, computed |
| `ttl` | number, optional+computed |

### Resource `contabo_remedy`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `created_date` | string, computed |
| `customer_id` | string, computed |
| `duration_ms` | number, computed |
| `id` | number, computed |
| `internal` | bool, computed |
| `internal_note` | string, computed |
| `modified_date` | string, computed |
| `name` | string, computed |
| `note` | string, computed |
| `object_id` | string, required |
| `object_type` | string, optional+computed |
| `remedy_collection_id` | number, optional+computed |
| `remedy_template_id` | number, required |
| `status` | string, computed |
| `tenant_id` | string, computed |
| `timeouts` | block single, optional |
| `timeouts.create` | string, optional |
| `triggers` | map(string), optional |

### Resource `contabo_role`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `access_all_resources` | bool, optional+computed |
| `admin` | bool, optional+computed |
| `customer_id` | string, computed |
| `id` | number, computed |
| `name` | string, required |
| `permissions` | set(object), optional+computed |
| `permissions.actions` | set(string), required |
| `permissions.api_name` | string, required |
| `permissions.resources` | set(number), optional |
| `tenant_id` | string, computed |
| `type` | string, computed |

### Resource `contabo_snapshot_rollback`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `instance_id` | number, required |
| `snapshot_id` | string, required |
| `triggers` | map(string), optional |

### Resource `contabo_user`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `email` | string, required |
| `email_verified` | bool, computed |
| `enabled` | bool, optional+computed |
| `first_name` | string, required |
| `id` | string, computed |
| `last_name` | string, required |
| `locale` | string, required |
| `owner` | bool, computed |
| `roles` | set(number), optional+computed |
| `secondary_email` | bool, optional+computed |
| `secondary_email_address` | string, computed |
| `send_invoice_email` | bool, optional+computed |
| `tenant_id` | string, computed |
| `totp` | bool, optional+computed |

### Resource `contabo_user_client_secret`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `secret` | string, computed, **sensitive** |
| `tenant_id` | string, computed |
| `triggers` | map(string), optional |

### Resource `contabo_user_email_change_request`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `triggers` | map(string), optional |
| `user_id` | string, required |

### Resource `contabo_user_email_verification`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `redirect_url` | string, optional |
| `triggers` | map(string), optional |
| `user_id` | string, required |

### Resource `contabo_user_password_reset`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `redirect_url` | string, optional |
| `triggers` | map(string), optional |
| `user_id` | string, required |

### Resource `contabo_user_recovery_codes_reset`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `triggers` | map(string), optional |
| `user_id` | string, required |

### Resource `contabo_vip_assignment`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `ip` | string, required |
| `resource_id` | number, required |
| `resource_type` | string, optional+computed |
| `timeouts` | block single, optional |
| `timeouts.create` | string, optional |
| `timeouts.delete` | string, optional |

### Data source `contabo_firewall`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `created_date` | string, optional+computed | string, computed | both but different |
| `customer_id` | absent | string, computed | only in ours |
| `description` | string, optional | string, computed | both but different |
| `id` | string, computed | string, required | both but different |
| `instance_ids` | set(number), optional | absent | only in the official one |
| `instance_status` | absent | list(object), computed | only in ours |
| `instance_status.error_message` | absent | string, computed | only in ours |
| `instance_status.instance_id` | absent | number, computed | only in ours |
| `instance_status.status` | absent | string, computed | only in ours |
| `instances` | absent | list(object), computed | only in ours |
| `instances.data_center_name` | absent | string, computed | only in ours |
| `instances.data_center_slug` | absent | string, computed | only in ours |
| `instances.display_name` | absent | string, computed | only in ours |
| `instances.instance_id` | absent | number, computed | only in ours |
| `instances.ip_config` | absent | object, computed | only in ours |
| `instances.ip_config.v4` | absent | object, computed | only in ours |
| `instances.ip_config.v4.gateway` | absent | string, computed | only in ours |
| `instances.ip_config.v4.ip` | absent | string, computed | only in ours |
| `instances.ip_config.v4.netmask_cidr` | absent | number, computed | only in ours |
| `instances.ip_config.v6` | absent | object, computed | only in ours |
| `instances.ip_config.v6.gateway` | absent | string, computed | only in ours |
| `instances.ip_config.v6.ip` | absent | string, computed | only in ours |
| `instances.ip_config.v6.netmask_cidr` | absent | number, computed | only in ours |
| `instances.name` | absent | string, computed | only in ours |
| `instances.product_id` | absent | string, computed | only in ours |
| `instances.region_name` | absent | string, computed | only in ours |
| `instances.region_slug` | absent | string, computed | only in ours |
| `instances_status` | block list, optional | absent | only in the official one |
| `instances_status.error_message` | string, optional+computed | absent | only in the official one |
| `instances_status.instance_id` | number, computed | absent | only in the official one |
| `instances_status.status` | string, computed | absent | only in the official one |
| `name` | string, required | string, computed | both but different |
| `rules` | block list, optional | object, computed | both but different |
| `rules.inbound` | block list, optional | list(object), computed | both but different |
| `rules.inbound.action` | string, optional+computed | string, computed | both but different |
| `rules.inbound.dest_ports` | set(string), optional | list(string), computed | both but different |
| `rules.inbound.display_name` | absent | string, computed | only in ours |
| `rules.inbound.protocol` | string, optional+computed | string, computed | both but different |
| `rules.inbound.src_cidr` | block list, optional | object, computed | both but different |
| `rules.inbound.src_cidr.ipv4` | set(string), optional | list(string), computed | both but different |
| `rules.inbound.src_cidr.ipv6` | set(string), optional | list(string), computed | both but different |
| `rules.inbound.status` | string, optional | string, computed | both but different |
| `status` | string, required | string, computed | both but different |
| `tenant_id` | absent | string, computed | only in ours |
| `updated_date` | absent | string, computed | only in ours |

Same type and mode in both: none.

### Data source `contabo_image`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `customer_id` | absent | string, computed | only in ours |
| `description` | string, optional+computed | string, computed | both but different |
| `gpu` | absent | bool, computed | only in ours |
| `last_modified_date` | absent | string, computed | only in ours |
| `last_updated` | string, computed | absent | only in the official one |
| `size_mb` | absent | number, computed | only in ours |
| `tenant_id` | absent | string, computed | only in ours |
| `url` | absent | string, computed | only in ours |

Same type and mode in both: `creation_date`, `error_message`, `format`, `id`, `name`, `os_type`, `standard_image`, `status`, `uploaded_size_mb`, `version`.

### Data source `contabo_instance`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `add_ons` | block list, optional | list(object), computed | both but different |
| `add_ons.id` | string, optional+computed | number, computed | both but different |
| `add_ons.quantity` | number, optional+computed | number, computed | both but different |
| `additional_ips` | absent | list(object), computed | only in ours |
| `additional_ips.v4` | absent | object, computed | only in ours |
| `additional_ips.v4.gateway` | absent | string, computed | only in ours |
| `additional_ips.v4.ip` | absent | string, computed | only in ours |
| `additional_ips.v4.netmask_cidr` | absent | number, computed | only in ours |
| `additional_ips_v4` | list(object{gateway:string, ip:string, netmask_cidr:number}), computed | absent | only in the official one |
| `application_id` | absent | string, computed | only in ours |
| `cancel_date` | string, optional+computed | string, computed | both but different |
| `customer_id` | absent | string, computed | only in ours |
| `data_center` | absent | string, computed | only in ours |
| `default_user` | string, optional+computed | string, computed | both but different |
| `display_name` | string, optional+computed | string, computed | both but different |
| `gpu_model` | absent | string, computed | only in ours |
| `gpu_vendor` | absent | string, computed | only in ours |
| `id` | string, required | number, required | both but different |
| `image_id` | string, optional+computed | string, computed | both but different |
| `ip_config` | list(object{v4:list(object{gateway:string, ip:string, netmask_cidr:number}), v6:list(object{gateway:string, ip:string, netmask_cidr:number})}), computed | object, computed | both but different |
| `ip_config.v4` | absent | object, computed | only in ours |
| `ip_config.v4.gateway` | absent | string, computed | only in ours |
| `ip_config.v4.ip` | absent | string, computed | only in ours |
| `ip_config.v4.netmask_cidr` | absent | number, computed | only in ours |
| `ip_config.v6` | absent | object, computed | only in ours |
| `ip_config.v6.gateway` | absent | string, computed | only in ours |
| `ip_config.v6.ip` | absent | string, computed | only in ours |
| `ip_config.v6.netmask_cidr` | absent | number, computed | only in ours |
| `last_updated` | string, computed | absent | only in the official one |
| `license` | string, optional+computed | absent | only in the official one |
| `period` | number, computed | absent | only in the official one |
| `product_id` | string, optional+computed | string, computed | both but different |
| `product_name` | absent | string, computed | only in ours |
| `region` | string, optional+computed | string, computed | both but different |
| `region_name` | absent | string, computed | only in ours |
| `ssh_keys` | list(number), optional+computed | set(number), computed | both but different |
| `tenant_id` | absent | string, computed | only in ours |
| `user_data` | string, optional+computed | absent | only in the official one |
| `v_host_name` | absent | string, computed | only in ours |
| `v_host_number` | absent | number, computed | only in ours |

Same type and mode in both: `cpu_cores`, `created_date`, `disk_mb`, `error_message`, `mac_address`, `name`, `os_type`, `product_type`, `ram_mb`, `status`, `v_host_id`.

### Data source `contabo_instance_snapshot` (ours: `contabo_snapshot`)

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `customer_id` | absent | string, computed | only in ours |
| `description` | string, optional | string, computed | both but different |
| `instance_id` | string, optional | number, required | both but different |
| `name` | string, optional | string, computed | both but different |
| `tenant_id` | absent | string, computed | only in ours |

Same type and mode in both: `auto_delete_date`, `created_date`, `id`, `image_id`, `image_name`.

### Data source `contabo_object_storage`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `auto_scaling` | block list, optional | object, computed | both but different |
| `auto_scaling.error_message` | string, optional+computed | string, computed | both but different |
| `auto_scaling.size_limit_tb` | number, optional+computed | number, computed | both but different |
| `auto_scaling.state` | string, optional+computed | string, computed | both but different |
| `display_name` | string, optional | string, computed | both but different |
| `id` | string, optional | string, required | both but different |
| `region` | string, computed | absent | only in the official one |
| `region_name` | absent | string, computed | only in ours |

Same type and mode in both: `cancel_date`, `created_date`, `customer_id`, `data_center`, `s3_tenant_id`, `s3_url`, `status`, `tenant_id`, `total_purchased_space_tb`.

### Data source `contabo_object_storage_bucket`: only in the official one

| Attribute | Type and mode |
| --- | --- |
| `creation_date` | string, computed |
| `id` | string, optional+computed |
| `name` | string, optional |
| `object_storage_id` | string, required |
| `public_sharing` | bool, optional |
| `public_sharing_link` | string, computed |

### Data source `contabo_private_network`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `created_date` | string, optional+computed | string, computed | both but different |
| `customer_id` | absent | string, computed | only in ours |
| `description` | string, optional | string, computed | both but different |
| `id` | string, required | number, required | both but different |
| `instance_ids` | set(number), optional | absent | only in the official one |
| `instances` | list(object{display_name:string, error_message:string, instance_id:string, name:string, private_ip_config:list(object{v4:list(object{gateway:string, ip:string, netmask_cidr:number})}), status:string}), computed | list(object), computed | both but different |
| `instances.display_name` | absent | string, computed | only in ours |
| `instances.error_message` | absent | string, computed | only in ours |
| `instances.instance_id` | absent | number, computed | only in ours |
| `instances.ip_config` | absent | object, computed | only in ours |
| `instances.ip_config.v4` | absent | object, computed | only in ours |
| `instances.ip_config.v4.gateway` | absent | string, computed | only in ours |
| `instances.ip_config.v4.ip` | absent | string, computed | only in ours |
| `instances.ip_config.v4.netmask_cidr` | absent | number, computed | only in ours |
| `instances.ip_config.v6` | absent | object, computed | only in ours |
| `instances.ip_config.v6.gateway` | absent | string, computed | only in ours |
| `instances.ip_config.v6.ip` | absent | string, computed | only in ours |
| `instances.ip_config.v6.netmask_cidr` | absent | number, computed | only in ours |
| `instances.name` | absent | string, computed | only in ours |
| `instances.private_ip_config` | absent | object, computed | only in ours |
| `instances.private_ip_config.v4` | absent | list(object), computed | only in ours |
| `instances.private_ip_config.v4.gateway` | absent | string, computed | only in ours |
| `instances.private_ip_config.v4.ip` | absent | string, computed | only in ours |
| `instances.private_ip_config.v4.netmask_cidr` | absent | number, computed | only in ours |
| `instances.product_id` | absent | string, computed | only in ours |
| `instances.status` | absent | string, computed | only in ours |
| `name` | string, optional | string, computed | both but different |
| `region` | string, optional | string, computed | both but different |
| `region_name` | string, optional+computed | string, computed | both but different |
| `tenant_id` | absent | string, computed | only in ours |
| `updated_at` | string, optional+computed | absent | only in the official one |

Same type and mode in both: `available_ips`, `cidr`, `data_center`.

### Data source `contabo_secret`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `created_at` | string, optional+computed | string, computed | both but different |
| `customer_id` | absent | string, computed | only in ours |
| `id` | string, required | number, required | both but different |
| `tenant_id` | absent | string, computed | only in ours |
| `updated_at` | string, optional+computed | string, computed | both but different |
| `value` | string, computed | string, computed, **sensitive** | both but different |

Same type and mode in both: `name`, `type`.

### Data source `contabo_tag`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `color` | string, optional+computed | string, computed | both but different |
| `customer_id` | absent | string, computed | only in ours |
| `description` | absent | string, computed | only in ours |
| `id` | string, required | number, required | both but different |
| `name` | string, optional+computed | string, computed | both but different |
| `tenant_id` | absent | string, computed | only in ours |

Same type and mode in both: none.

### Data source `contabo_tag_assignment`

| Attribute | Official | Ours | Difference |
| --- | --- | --- | --- |
| `customer_id` | absent | string, computed | only in ours |
| `id` | string, required | absent | only in the official one |
| `resource_id` | string, optional+computed | string, required | both but different |
| `resource_type` | string, optional+computed | string, required | both but different |
| `tag_id` | number, optional+computed | number, required | both but different |
| `tenant_id` | absent | string, computed | only in ours |

Same type and mode in both: `resource_name`, `tag_name`.

### Data source `contabo_accounts`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `accounts` | list(object), computed |
| `accounts.account_details` | object, computed |
| `accounts.account_details.company` | string, computed |
| `accounts.account_details.customer_id` | string, computed |
| `accounts.account_details.email` | string, computed |
| `accounts.account_details.first_name` | string, computed |
| `accounts.account_details.last_name` | string, computed |
| `accounts.account_details.tenant_id` | string, computed |
| `accounts.account_details.type` | string, computed |
| `accounts.customer_id` | string, computed |
| `accounts.default` | bool, computed |
| `accounts.email` | string, computed |
| `accounts.first_name` | string, computed |
| `accounts.last_name` | string, computed |
| `accounts.locale` | string, computed |
| `accounts.owner` | bool, computed |
| `accounts.role_name` | string, computed |
| `accounts.secondary_email` | bool, computed |
| `accounts.secondary_email_address` | string, computed |
| `accounts.tenant_id` | string, computed |
| `accounts.totp` | bool, computed |
| `accounts.user_id` | string, computed |
| `default` | bool, optional |
| `email` | string, optional |

### Data source `contabo_api_permissions`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `api_name` | string, optional |
| `api_permissions` | list(object), computed |
| `api_permissions.actions` | set(string), computed |
| `api_permissions.api_name` | string, computed |

### Data source `contabo_check`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `check_collection_id` | number, computed |
| `check_template_id` | number, computed |
| `created_date` | string, computed |
| `customer_id` | string, computed |
| `duration_ms` | number, computed |
| `id` | number, required |
| `internal` | bool, computed |
| `internal_note` | string, computed |
| `modified_date` | string, computed |
| `name` | string, computed |
| `note` | string, computed |
| `object_id` | string, computed |
| `object_type` | string, computed |
| `remedy_templates` | list(object), computed |
| `remedy_templates.description` | string, computed |
| `remedy_templates.id` | number, computed |
| `remedy_templates.name` | string, computed |
| `status` | string, computed |
| `tenant_id` | string, computed |

### Data source `contabo_check_collection`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `check_collection_template_id` | number, computed |
| `check_templates` | list(object), computed |
| `check_templates.check_id` | number, computed |
| `check_templates.check_template_id` | number, computed |
| `check_templates.ignore_errors` | bool, computed |
| `check_templates.parent_check_template_id` | number, computed |
| `check_templates.run_concurrent` | bool, computed |
| `checks` | list(object), computed |
| `checks.check_collection_id` | number, computed |
| `checks.check_template_id` | number, computed |
| `checks.created_date` | string, computed |
| `checks.customer_id` | string, computed |
| `checks.duration_ms` | number, computed |
| `checks.id` | number, computed |
| `checks.internal` | bool, computed |
| `checks.internal_note` | string, computed |
| `checks.modified_date` | string, computed |
| `checks.name` | string, computed |
| `checks.note` | string, computed |
| `checks.object_id` | string, computed |
| `checks.object_type` | string, computed |
| `checks.remedy_templates` | list(object), computed |
| `checks.remedy_templates.description` | string, computed |
| `checks.remedy_templates.id` | number, computed |
| `checks.remedy_templates.name` | string, computed |
| `checks.status` | string, computed |
| `checks.tenant_id` | string, computed |
| `created_date` | string, computed |
| `customer_id` | string, computed |
| `exclude_check_statuses` | set(string), optional |
| `id` | number, required |
| `internal` | bool, computed |
| `modified_date` | string, computed |
| `object_id` | string, computed |
| `object_type` | string, computed |
| `status` | string, computed |
| `tenant_id` | string, computed |

### Data source `contabo_check_collection_template`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `check_templates` | list(object), computed |
| `check_templates.check_template_id` | number, computed |
| `check_templates.ignore_errors` | bool, computed |
| `check_templates.parent_check_template_id` | number, computed |
| `check_templates.remedy_templates` | list(object), computed |
| `check_templates.remedy_templates.description` | string, computed |
| `check_templates.remedy_templates.id` | number, computed |
| `check_templates.remedy_templates.name` | string, computed |
| `check_templates.run_concurrent` | bool, computed |
| `created_date` | string, computed |
| `customer_id` | string, computed |
| `description` | string, computed |
| `id` | number, required |
| `internal` | bool, computed |
| `modified_date` | string, computed |
| `name` | string, computed |
| `object_type` | string, computed |
| `tenant_id` | string, computed |

### Data source `contabo_check_collection_templates`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `check_collection_templates` | list(object), computed |
| `check_collection_templates.check_templates` | list(object), computed |
| `check_collection_templates.check_templates.check_template_id` | number, computed |
| `check_collection_templates.check_templates.ignore_errors` | bool, computed |
| `check_collection_templates.check_templates.parent_check_template_id` | number, computed |
| `check_collection_templates.check_templates.remedy_templates` | list(object), computed |
| `check_collection_templates.check_templates.remedy_templates.description` | string, computed |
| `check_collection_templates.check_templates.remedy_templates.id` | number, computed |
| `check_collection_templates.check_templates.remedy_templates.name` | string, computed |
| `check_collection_templates.check_templates.run_concurrent` | bool, computed |
| `check_collection_templates.created_date` | string, computed |
| `check_collection_templates.customer_id` | string, computed |
| `check_collection_templates.description` | string, computed |
| `check_collection_templates.id` | number, computed |
| `check_collection_templates.internal` | bool, computed |
| `check_collection_templates.modified_date` | string, computed |
| `check_collection_templates.name` | string, computed |
| `check_collection_templates.object_type` | string, computed |
| `check_collection_templates.tenant_id` | string, computed |
| `creation_end_time` | string, optional |
| `creation_start_time` | string, optional |
| `modification_end_time` | string, optional |
| `modification_start_time` | string, optional |
| `object_type` | string, optional |

### Data source `contabo_check_collections`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `check_collection_template_id` | number, optional |
| `check_collections` | list(object), computed |
| `check_collections.check_collection_template_id` | number, computed |
| `check_collections.check_templates` | list(object), computed |
| `check_collections.check_templates.check_id` | number, computed |
| `check_collections.check_templates.check_template_id` | number, computed |
| `check_collections.check_templates.ignore_errors` | bool, computed |
| `check_collections.check_templates.parent_check_template_id` | number, computed |
| `check_collections.check_templates.run_concurrent` | bool, computed |
| `check_collections.checks` | list(object), computed |
| `check_collections.checks.check_collection_id` | number, computed |
| `check_collections.checks.check_template_id` | number, computed |
| `check_collections.checks.created_date` | string, computed |
| `check_collections.checks.customer_id` | string, computed |
| `check_collections.checks.duration_ms` | number, computed |
| `check_collections.checks.id` | number, computed |
| `check_collections.checks.internal` | bool, computed |
| `check_collections.checks.internal_note` | string, computed |
| `check_collections.checks.modified_date` | string, computed |
| `check_collections.checks.name` | string, computed |
| `check_collections.checks.note` | string, computed |
| `check_collections.checks.object_id` | string, computed |
| `check_collections.checks.object_type` | string, computed |
| `check_collections.checks.remedy_templates` | list(object), computed |
| `check_collections.checks.remedy_templates.description` | string, computed |
| `check_collections.checks.remedy_templates.id` | number, computed |
| `check_collections.checks.remedy_templates.name` | string, computed |
| `check_collections.checks.status` | string, computed |
| `check_collections.checks.tenant_id` | string, computed |
| `check_collections.created_date` | string, computed |
| `check_collections.customer_id` | string, computed |
| `check_collections.id` | number, computed |
| `check_collections.internal` | bool, computed |
| `check_collections.modified_date` | string, computed |
| `check_collections.object_id` | string, computed |
| `check_collections.object_type` | string, computed |
| `check_collections.status` | string, computed |
| `check_collections.tenant_id` | string, computed |
| `creation_end_time` | string, optional |
| `creation_start_time` | string, optional |
| `exclude_check_statuses` | set(string), optional |
| `modification_end_time` | string, optional |
| `modification_start_time` | string, optional |
| `object_id` | string, optional |
| `object_type` | string, optional |

### Data source `contabo_checks`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `check_collection_id` | number, optional |
| `check_template_id` | number, optional |
| `checks` | list(object), computed |
| `checks.check_collection_id` | number, computed |
| `checks.check_template_id` | number, computed |
| `checks.created_date` | string, computed |
| `checks.customer_id` | string, computed |
| `checks.duration_ms` | number, computed |
| `checks.id` | number, computed |
| `checks.internal` | bool, computed |
| `checks.internal_note` | string, computed |
| `checks.modified_date` | string, computed |
| `checks.name` | string, computed |
| `checks.note` | string, computed |
| `checks.object_id` | string, computed |
| `checks.object_type` | string, computed |
| `checks.remedy_templates` | list(object), computed |
| `checks.remedy_templates.description` | string, computed |
| `checks.remedy_templates.id` | number, computed |
| `checks.remedy_templates.name` | string, computed |
| `checks.status` | string, computed |
| `checks.tenant_id` | string, computed |
| `creation_end_time` | string, optional |
| `creation_start_time` | string, optional |
| `modification_end_time` | string, optional |
| `modification_start_time` | string, optional |
| `object_id` | string, optional |
| `object_type` | string, optional |
| `status` | string, optional |

### Data source `contabo_data_centers`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `data_centers` | list(object), computed |
| `data_centers.capabilities` | list(string), computed |
| `data_centers.customer_id` | string, computed |
| `data_centers.name` | string, computed |
| `data_centers.region_name` | string, computed |
| `data_centers.region_slug` | string, computed |
| `data_centers.s3_url` | string, computed |
| `data_centers.slug` | string, computed |
| `data_centers.tenant_id` | string, computed |
| `name` | string, optional |
| `region_name` | string, optional |
| `region_slug` | string, optional |
| `slug` | string, optional |

### Data source `contabo_dns_record_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.record_id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `entries.zone_name` | string, computed |
| `record_id` | number, optional |
| `request_id` | string, optional |
| `start_date` | string, optional |

### Data source `contabo_dns_records`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `records` | list(object), computed |
| `records.customer_id` | string, computed |
| `records.data` | string, computed |
| `records.flag` | number, computed |
| `records.id` | number, computed |
| `records.name` | string, computed |
| `records.port` | number, computed |
| `records.prio` | number, computed |
| `records.tag` | string, computed |
| `records.tenant_id` | string, computed |
| `records.ttl` | number, computed |
| `records.type` | string, computed |
| `records.weight` | number, computed |
| `search` | string, optional |
| `zone_name` | string, required |

### Data source `contabo_dns_zone`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `tenant_id` | string, computed |
| `zone_name` | string, required |

### Data source `contabo_dns_zone_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `entries.zone_name` | string, computed |
| `request_id` | string, optional |
| `start_date` | string, optional |
| `zone_name` | string, optional |

### Data source `contabo_dns_zones`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, optional |
| `dns_zones` | list(object), computed |
| `dns_zones.customer_id` | string, computed |
| `dns_zones.tenant_id` | string, computed |
| `dns_zones.zone_name` | string, computed |
| `tenant_id` | string, optional |
| `zone_name` | string, optional |

### Data source `contabo_domain`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `cancel_date` | string, computed |
| `cancelled` | bool, computed |
| `customer_id` | string, computed |
| `dnssec_keys` | list(string), computed |
| `domain` | string, required |
| `domain_puny` | string, computed |
| `handles` | object, computed |
| `handles.admin` | string, computed |
| `handles.owner` | string, computed |
| `handles.tech` | string, computed |
| `handles.zone` | string, computed |
| `locked` | bool, computed |
| `nameservers` | list(string), computed |
| `registration_date` | string, computed |
| `renewal_date` | string, computed |
| `sld` | string, computed |
| `status` | string, computed |
| `status_error_code` | string, computed |
| `status_error_message` | string, computed |
| `tenant_id` | string, computed |
| `termination_date` | string, computed |
| `tld` | string, computed |
| `transfer_out_confirmation` | bool, computed |

### Data source `contabo_domain_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `domain` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.domain` | string, computed |
| `entries.id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `request_id` | string, optional |
| `start_date` | string, optional |

### Data source `contabo_domain_availability`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `available` | bool, computed |
| `domain` | string, required |

### Data source `contabo_domain_dnssec_keys`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `domain` | string, required |
| `keys` | list(object), computed |
| `keys.algorithm` | number, computed |
| `keys.flags` | number, computed |
| `keys.key` | string, computed |
| `keys.key_tag` | number, computed |
| `keys.protocol` | number, computed |
| `keys.public_key` | string, computed |
| `keys.role` | string, computed |
| `nameservers` | list(object), computed |
| `nameservers.address` | string, computed |
| `nameservers.hostname` | string, computed |
| `nameservers.status` | string, computed |
| `status` | string, computed |

### Data source `contabo_domain_handle`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `address` | object, computed |
| `address.city` | string, computed |
| `address.country` | string, computed |
| `address.region` | string, computed |
| `address.siret` | string, computed |
| `address.street` | string, computed |
| `address.street_number` | string, computed |
| `address.zip_code` | string, computed |
| `alias` | string, computed |
| `birth_info` | object, computed |
| `birth_info.city` | string, computed |
| `birth_info.country` | string, computed |
| `birth_info.date` | string, computed |
| `birth_info.zip_code` | string, computed |
| `customer_id` | string, computed |
| `email` | string, computed |
| `fax` | object, computed |
| `fax.number` | string, computed |
| `fax.prefix` | string, computed |
| `first_name` | string, computed |
| `gender` | string, computed |
| `handle_type` | string, computed |
| `id` | string, required |
| `is_default` | bool, computed |
| `last_name` | string, computed |
| `legal_status` | string, computed |
| `nic_it_entity_type` | string, computed |
| `organization` | string, computed |
| `phone` | object, computed |
| `phone.number` | string, computed |
| `phone.prefix` | string, computed |
| `pin` | string, computed, **sensitive** |
| `sidn_legal_form` | string, computed |
| `sidn_legal_form_reg_no` | string, computed |
| `tenant_id` | string, computed |

### Data source `contabo_domain_handle_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.handle_id` | string, computed |
| `entries.id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `handle_id` | string, optional |
| `request_id` | string, optional |
| `start_date` | string, optional |

### Data source `contabo_domain_handles`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `countries` | list(string), optional |
| `domain_handles` | list(object), computed |
| `domain_handles.address` | object, computed |
| `domain_handles.address.city` | string, computed |
| `domain_handles.address.country` | string, computed |
| `domain_handles.address.region` | string, computed |
| `domain_handles.address.siret` | string, computed |
| `domain_handles.address.street` | string, computed |
| `domain_handles.address.street_number` | string, computed |
| `domain_handles.address.zip_code` | string, computed |
| `domain_handles.alias` | string, computed |
| `domain_handles.birth_info` | object, computed |
| `domain_handles.birth_info.city` | string, computed |
| `domain_handles.birth_info.country` | string, computed |
| `domain_handles.birth_info.date` | string, computed |
| `domain_handles.birth_info.zip_code` | string, computed |
| `domain_handles.customer_id` | string, computed |
| `domain_handles.email` | string, computed |
| `domain_handles.fax` | object, computed |
| `domain_handles.fax.number` | string, computed |
| `domain_handles.fax.prefix` | string, computed |
| `domain_handles.first_name` | string, computed |
| `domain_handles.gender` | string, computed |
| `domain_handles.handle_type` | string, computed |
| `domain_handles.id` | string, computed |
| `domain_handles.is_default` | bool, computed |
| `domain_handles.last_name` | string, computed |
| `domain_handles.legal_status` | string, computed |
| `domain_handles.nic_it_entity_type` | string, computed |
| `domain_handles.organization` | string, computed |
| `domain_handles.phone` | object, computed |
| `domain_handles.phone.number` | string, computed |
| `domain_handles.phone.prefix` | string, computed |
| `domain_handles.pin` | string, computed, **sensitive** |
| `domain_handles.sidn_legal_form` | string, computed |
| `domain_handles.sidn_legal_form_reg_no` | string, computed |
| `domain_handles.tenant_id` | string, computed |
| `first_name` | string, optional |
| `handle_type` | string, optional |
| `last_name` | string, optional |
| `name` | string, optional |
| `search` | string, optional |
| `show_defaults` | bool, optional |

### Data source `contabo_domain_pending_actions`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `domain_pending_actions` | list(object), computed |
| `domain_pending_actions.created_on` | string, computed |
| `domain_pending_actions.domain` | string, computed |
| `domain_pending_actions.domain_id` | string, computed |
| `domain_pending_actions.event_id` | string, computed |
| `domain_pending_actions.event_type` | string, computed |

### Data source `contabo_domain_suggestions`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `domain_suggestions` | list(object), computed |
| `domain_suggestions.available` | bool, computed |
| `domain_suggestions.domain` | string, computed |
| `domain_suggestions.premium` | bool, computed |
| `limit` | number, optional |
| `premium` | bool, optional |
| `query` | string, required |
| `tlds` | list(string), optional |

### Data source `contabo_domain_tld_contact_requirements`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `attributes` | list(object), computed |
| `attributes.conditions` | list(object), computed |
| `attributes.conditions.field` | string, computed |
| `attributes.conditions.operator` | string, computed |
| `attributes.conditions.values` | list(string), computed |
| `attributes.key` | string, computed |
| `attributes.required` | bool, computed |
| `attributes.roles` | list(string), computed |
| `attributes.type` | string, computed |
| `attributes.values` | list(string), computed |
| `local_presence` | object, computed |
| `local_presence.eligible_countries` | list(string), computed |
| `local_presence.exemptions` | list(object), computed |
| `local_presence.exemptions.field` | string, computed |
| `local_presence.exemptions.operator` | string, computed |
| `local_presence.exemptions.values` | list(string), computed |
| `local_presence.required` | bool, computed |
| `local_presence.requirements` | list(string), computed |
| `local_presence.roles` | list(string), computed |
| `roles` | list(object), computed |
| `roles.max` | number, computed |
| `roles.min` | number, computed |
| `roles.role` | string, computed |
| `tld` | string, required |

### Data source `contabo_domain_tlds_contact_requirements`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `tlds` | list(object), computed |
| `tlds.attributes` | list(object), computed |
| `tlds.attributes.conditions` | list(object), computed |
| `tlds.attributes.conditions.field` | string, computed |
| `tlds.attributes.conditions.operator` | string, computed |
| `tlds.attributes.conditions.values` | list(string), computed |
| `tlds.attributes.key` | string, computed |
| `tlds.attributes.required` | bool, computed |
| `tlds.attributes.roles` | list(string), computed |
| `tlds.attributes.type` | string, computed |
| `tlds.attributes.values` | list(string), computed |
| `tlds.local_presence` | object, computed |
| `tlds.local_presence.eligible_countries` | list(string), computed |
| `tlds.local_presence.exemptions` | list(object), computed |
| `tlds.local_presence.exemptions.field` | string, computed |
| `tlds.local_presence.exemptions.operator` | string, computed |
| `tlds.local_presence.exemptions.values` | list(string), computed |
| `tlds.local_presence.required` | bool, computed |
| `tlds.local_presence.requirements` | list(string), computed |
| `tlds.local_presence.roles` | list(string), computed |
| `tlds.roles` | list(object), computed |
| `tlds.roles.max` | number, computed |
| `tlds.roles.min` | number, computed |
| `tlds.roles.role` | string, computed |
| `tlds.tld` | string, computed |

### Data source `contabo_domains`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `domains` | list(object), computed |
| `domains.cancel_date` | string, computed |
| `domains.cancelled` | bool, computed |
| `domains.customer_id` | string, computed |
| `domains.dnssec_keys` | list(string), computed |
| `domains.domain` | string, computed |
| `domains.domain_puny` | string, computed |
| `domains.handles` | object, computed |
| `domains.handles.admin` | string, computed |
| `domains.handles.owner` | string, computed |
| `domains.handles.tech` | string, computed |
| `domains.handles.zone` | string, computed |
| `domains.locked` | bool, computed |
| `domains.nameservers` | list(string), computed |
| `domains.registration_date` | string, computed |
| `domains.renewal_date` | string, computed |
| `domains.sld` | string, computed |
| `domains.status` | string, computed |
| `domains.status_error_code` | string, computed |
| `domains.status_error_message` | string, computed |
| `domains.tenant_id` | string, computed |
| `domains.termination_date` | string, computed |
| `domains.tld` | string, computed |
| `domains.transfer_out_confirmation` | bool, computed |
| `handle_id` | string, optional |
| `sld` | string, optional |
| `status` | string, optional |
| `tld` | string, optional |

### Data source `contabo_firewall_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.firewall_id` | string, computed |
| `entries.id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `firewall_id` | string, optional |
| `request_id` | string, optional |
| `start_date` | string, optional |

### Data source `contabo_firewall_preset_rules`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `name` | string, optional |
| `preset_rules` | map(object), computed |
| `preset_rules.inbound` | list(object), computed |
| `preset_rules.inbound.action` | string, computed |
| `preset_rules.inbound.dest_ports` | list(string), computed |
| `preset_rules.inbound.display_name` | string, computed |
| `preset_rules.inbound.protocol` | string, computed |
| `preset_rules.inbound.src_cidr` | object, computed |
| `preset_rules.inbound.src_cidr.ipv4` | list(string), computed |
| `preset_rules.inbound.src_cidr.ipv6` | list(string), computed |
| `preset_rules.inbound.status` | string, computed |

### Data source `contabo_firewalls`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `firewalls` | list(object), computed |
| `firewalls.created_date` | string, computed |
| `firewalls.customer_id` | string, computed |
| `firewalls.description` | string, computed |
| `firewalls.id` | string, computed |
| `firewalls.instance_status` | list(object), computed |
| `firewalls.instance_status.error_message` | string, computed |
| `firewalls.instance_status.instance_id` | number, computed |
| `firewalls.instance_status.status` | string, computed |
| `firewalls.instances` | list(object), computed |
| `firewalls.instances.data_center_name` | string, computed |
| `firewalls.instances.data_center_slug` | string, computed |
| `firewalls.instances.display_name` | string, computed |
| `firewalls.instances.instance_id` | number, computed |
| `firewalls.instances.ip_config` | object, computed |
| `firewalls.instances.ip_config.v4` | object, computed |
| `firewalls.instances.ip_config.v4.gateway` | string, computed |
| `firewalls.instances.ip_config.v4.ip` | string, computed |
| `firewalls.instances.ip_config.v4.netmask_cidr` | number, computed |
| `firewalls.instances.ip_config.v6` | object, computed |
| `firewalls.instances.ip_config.v6.gateway` | string, computed |
| `firewalls.instances.ip_config.v6.ip` | string, computed |
| `firewalls.instances.ip_config.v6.netmask_cidr` | number, computed |
| `firewalls.instances.name` | string, computed |
| `firewalls.instances.product_id` | string, computed |
| `firewalls.instances.region_name` | string, computed |
| `firewalls.instances.region_slug` | string, computed |
| `firewalls.name` | string, computed |
| `firewalls.rules` | object, computed |
| `firewalls.rules.inbound` | list(object), computed |
| `firewalls.rules.inbound.action` | string, computed |
| `firewalls.rules.inbound.dest_ports` | list(string), computed |
| `firewalls.rules.inbound.display_name` | string, computed |
| `firewalls.rules.inbound.protocol` | string, computed |
| `firewalls.rules.inbound.src_cidr` | object, computed |
| `firewalls.rules.inbound.src_cidr.ipv4` | list(string), computed |
| `firewalls.rules.inbound.src_cidr.ipv6` | list(string), computed |
| `firewalls.rules.inbound.status` | string, computed |
| `firewalls.status` | string, computed |
| `firewalls.tenant_id` | string, computed |
| `firewalls.updated_date` | string, computed |
| `instance_ids` | list(number), optional |
| `name` | string, optional |

### Data source `contabo_image_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.image_id` | string, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `image_id` | string, optional |
| `request_id` | string, optional |
| `start_date` | string, optional |

### Data source `contabo_image_stats`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `current_images_count` | number, computed |
| `customer_id` | string, computed |
| `free_size_mb` | number, computed |
| `tenant_id` | string, computed |
| `total_size_mb` | number, computed |
| `used_size_mb` | number, computed |

### Data source `contabo_images`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `gpu` | bool, optional |
| `images` | list(object), computed |
| `images.creation_date` | string, computed |
| `images.customer_id` | string, computed |
| `images.description` | string, computed |
| `images.error_message` | string, computed |
| `images.format` | string, computed |
| `images.gpu` | bool, computed |
| `images.id` | string, computed |
| `images.last_modified_date` | string, computed |
| `images.name` | string, computed |
| `images.os_type` | string, computed |
| `images.size_mb` | number, computed |
| `images.standard_image` | bool, computed |
| `images.status` | string, computed |
| `images.tags` | list(object), computed |
| `images.tags.id` | number, computed |
| `images.tags.name` | string, computed |
| `images.tenant_id` | string, computed |
| `images.uploaded_size_mb` | number, computed |
| `images.url` | string, computed |
| `images.version` | string, computed |
| `name` | string, optional |
| `search` | string, optional |
| `standard_image` | bool, optional |

### Data source `contabo_instance_action_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.instance_id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `instance_id` | number, optional |
| `request_id` | string, optional |
| `start_date` | string, optional |

### Data source `contabo_instance_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.instance_id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `instance_id` | number, optional |
| `request_id` | string, optional |
| `start_date` | string, optional |

### Data source `contabo_instance_products`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `instance_id` | number, required |
| `products` | list(object), computed |
| `products.addons_price` | number, computed |
| `products.backup_available` | bool, computed |
| `products.backup_price` | number, computed |
| `products.category` | string, computed |
| `products.cpu_cores` | number, computed |
| `products.current` | bool, computed |
| `products.disk_size_gb` | number, computed |
| `products.frontend_name` | string, computed |
| `products.has_backup_addon` | bool, computed |
| `products.has_location_fee` | bool, computed |
| `products.has_storage_extension` | bool, computed |
| `products.has_windows` | bool, computed |
| `products.live_migration_available` | bool, computed |
| `products.live_migration_disabled_reason` | string, computed |
| `products.location_change_required` | bool, computed |
| `products.location_fee_price` | number, computed |
| `products.name` | string, computed |
| `products.net_speed` | number, computed |
| `products.offer_id` | number, computed |
| `products.price_difference_with_storage_extension` | number, computed |
| `products.price_difference_without_storage_extension` | number, computed |
| `products.product_id` | string, computed |
| `products.ram_size_gb` | number, computed |
| `products.required_confirmations` | list(string), computed |
| `products.snapshots` | number, computed |
| `products.storage_extension_available` | bool, computed |
| `products.storage_extension_price` | number, computed |
| `products.upgrade_discount` | number, computed |
| `products.vs_original_price` | number, computed |
| `products.vs_price` | number, computed |
| `products.windows_price` | number, computed |

### Data source `contabo_instance_region_change_check`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `allowed` | bool, computed |
| `errors` | list(string), computed |
| `instance_id` | number, required |

### Data source `contabo_instances`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `add_on_ids` | list(number), optional |
| `customer_id` | string, optional |
| `data_center` | string, optional |
| `display_name` | string, optional |
| `instance_ids` | list(number), optional |
| `instances` | list(object), computed |
| `instances.add_ons` | list(object), computed |
| `instances.add_ons.id` | number, computed |
| `instances.add_ons.quantity` | number, computed |
| `instances.additional_ips` | list(object), computed |
| `instances.additional_ips.v4` | object, computed |
| `instances.additional_ips.v4.gateway` | string, computed |
| `instances.additional_ips.v4.ip` | string, computed |
| `instances.additional_ips.v4.netmask_cidr` | number, computed |
| `instances.application_id` | string, computed |
| `instances.cancel_date` | string, computed |
| `instances.cpu_cores` | number, computed |
| `instances.created_date` | string, computed |
| `instances.customer_id` | string, computed |
| `instances.data_center` | string, computed |
| `instances.default_user` | string, computed |
| `instances.disk_mb` | number, computed |
| `instances.display_name` | string, computed |
| `instances.error_message` | string, computed |
| `instances.gpu_model` | string, computed |
| `instances.gpu_vendor` | string, computed |
| `instances.id` | number, computed |
| `instances.image_id` | string, computed |
| `instances.ip_config` | object, computed |
| `instances.ip_config.v4` | object, computed |
| `instances.ip_config.v4.gateway` | string, computed |
| `instances.ip_config.v4.ip` | string, computed |
| `instances.ip_config.v4.netmask_cidr` | number, computed |
| `instances.ip_config.v6` | object, computed |
| `instances.ip_config.v6.gateway` | string, computed |
| `instances.ip_config.v6.ip` | string, computed |
| `instances.ip_config.v6.netmask_cidr` | number, computed |
| `instances.mac_address` | string, computed |
| `instances.name` | string, computed |
| `instances.os_type` | string, computed |
| `instances.product_id` | string, computed |
| `instances.product_name` | string, computed |
| `instances.product_type` | string, computed |
| `instances.ram_mb` | number, computed |
| `instances.region` | string, computed |
| `instances.region_name` | string, computed |
| `instances.ssh_keys` | set(number), computed |
| `instances.status` | string, computed |
| `instances.tenant_id` | string, computed |
| `instances.v_host_id` | number, computed |
| `instances.v_host_name` | string, computed |
| `instances.v_host_number` | number, computed |
| `ip_config` | bool, optional |
| `name` | string, optional |
| `product_ids` | list(string), optional |
| `product_types` | list(string), optional |
| `region` | string, optional |
| `search` | string, optional |
| `status` | string, optional |
| `suspended` | bool, optional |
| `tenant_id` | string, optional |

### Data source `contabo_object_storage_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.object_storage_id` | string, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `object_storage_id` | string, optional |
| `request_id` | string, optional |
| `start_date` | string, optional |

### Data source `contabo_object_storage_credential`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `access_key` | string, computed |
| `customer_id` | string, computed |
| `display_name` | string, computed |
| `id` | number, required |
| `object_storage_id` | string, required |
| `region_name` | string, computed |
| `secret_key` | string, computed, **sensitive** |
| `tenant_id` | string, computed |
| `user_id` | string, required |

### Data source `contabo_object_storage_credentials`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `display_name` | string, optional |
| `object_storage_credentials` | list(object), computed |
| `object_storage_credentials.access_key` | string, computed |
| `object_storage_credentials.customer_id` | string, computed |
| `object_storage_credentials.display_name` | string, computed |
| `object_storage_credentials.id` | number, computed |
| `object_storage_credentials.object_storage_id` | string, computed |
| `object_storage_credentials.region_name` | string, computed |
| `object_storage_credentials.secret_key` | string, computed, **sensitive** |
| `object_storage_credentials.tenant_id` | string, computed |
| `object_storage_id` | string, optional |
| `region_name` | string, optional |
| `user_id` | string, required |

### Data source `contabo_object_storage_stats`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `number_of_objects` | number, computed |
| `object_storage_id` | string, required |
| `tenant_id` | string, computed |
| `used_space_percentage` | number, computed |
| `used_space_tb` | number, computed |

### Data source `contabo_object_storages`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `data_center_name` | string, optional |
| `display_name` | string, optional |
| `object_storages` | list(object), computed |
| `object_storages.auto_scaling` | object, computed |
| `object_storages.auto_scaling.error_message` | string, computed |
| `object_storages.auto_scaling.size_limit_tb` | number, computed |
| `object_storages.auto_scaling.state` | string, computed |
| `object_storages.cancel_date` | string, computed |
| `object_storages.created_date` | string, computed |
| `object_storages.customer_id` | string, computed |
| `object_storages.data_center` | string, computed |
| `object_storages.display_name` | string, computed |
| `object_storages.id` | string, computed |
| `object_storages.region_name` | string, computed |
| `object_storages.s3_tenant_id` | string, computed |
| `object_storages.s3_url` | string, computed |
| `object_storages.status` | string, computed |
| `object_storages.tenant_id` | string, computed |
| `object_storages.total_purchased_space_tb` | number, computed |
| `region` | string, optional |
| `s3_tenant_id` | string, optional |

### Data source `contabo_private_network_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.private_network_id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `private_network_id` | number, optional |
| `request_id` | string, optional |
| `start_date` | string, optional |

### Data source `contabo_private_networks`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `data_center` | string, optional |
| `instance_ids` | list(number), optional |
| `name` | string, optional |
| `private_networks` | list(object), computed |
| `private_networks.available_ips` | number, computed |
| `private_networks.cidr` | string, computed |
| `private_networks.created_date` | string, computed |
| `private_networks.customer_id` | string, computed |
| `private_networks.data_center` | string, computed |
| `private_networks.description` | string, computed |
| `private_networks.id` | number, computed |
| `private_networks.instances` | list(object), computed |
| `private_networks.instances.display_name` | string, computed |
| `private_networks.instances.error_message` | string, computed |
| `private_networks.instances.instance_id` | number, computed |
| `private_networks.instances.ip_config` | object, computed |
| `private_networks.instances.ip_config.v4` | object, computed |
| `private_networks.instances.ip_config.v4.gateway` | string, computed |
| `private_networks.instances.ip_config.v4.ip` | string, computed |
| `private_networks.instances.ip_config.v4.netmask_cidr` | number, computed |
| `private_networks.instances.ip_config.v6` | object, computed |
| `private_networks.instances.ip_config.v6.gateway` | string, computed |
| `private_networks.instances.ip_config.v6.ip` | string, computed |
| `private_networks.instances.ip_config.v6.netmask_cidr` | number, computed |
| `private_networks.instances.name` | string, computed |
| `private_networks.instances.private_ip_config` | object, computed |
| `private_networks.instances.private_ip_config.v4` | list(object), computed |
| `private_networks.instances.private_ip_config.v4.gateway` | string, computed |
| `private_networks.instances.private_ip_config.v4.ip` | string, computed |
| `private_networks.instances.private_ip_config.v4.netmask_cidr` | number, computed |
| `private_networks.instances.product_id` | string, computed |
| `private_networks.instances.status` | string, computed |
| `private_networks.name` | string, computed |
| `private_networks.region` | string, computed |
| `private_networks.region_name` | string, computed |
| `private_networks.tenant_id` | string, computed |
| `region` | string, optional |

### Data source `contabo_ptr_record`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `ip` | string, required |
| `ptr` | string, computed |
| `tenant_id` | string, computed |
| `ttl` | number, computed |

### Data source `contabo_ptr_records`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, optional |
| `ips` | list(string), optional |
| `ptr_records` | list(object), computed |
| `ptr_records.customer_id` | string, computed |
| `ptr_records.ip` | string, computed |
| `ptr_records.ptr` | string, computed |
| `ptr_records.tenant_id` | string, computed |
| `ptr_records.ttl` | number, computed |
| `search` | string, optional |
| `tenant_id` | string, optional |

### Data source `contabo_remedies`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `creation_end_time` | string, optional |
| `creation_start_time` | string, optional |
| `modification_end_time` | string, optional |
| `modification_start_time` | string, optional |
| `object_id` | string, optional |
| `object_type` | string, optional |
| `remedies` | list(object), computed |
| `remedies.created_date` | string, computed |
| `remedies.customer_id` | string, computed |
| `remedies.duration_ms` | number, computed |
| `remedies.id` | number, computed |
| `remedies.internal` | bool, computed |
| `remedies.internal_note` | string, computed |
| `remedies.modified_date` | string, computed |
| `remedies.name` | string, computed |
| `remedies.note` | string, computed |
| `remedies.object_id` | string, computed |
| `remedies.object_type` | string, computed |
| `remedies.remedy_collection_id` | number, computed |
| `remedies.remedy_template_id` | number, computed |
| `remedies.status` | string, computed |
| `remedies.tenant_id` | string, computed |
| `remedy_collection_id` | number, optional |
| `remedy_template_id` | number, optional |
| `status` | string, optional |

### Data source `contabo_remedy`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `created_date` | string, computed |
| `customer_id` | string, computed |
| `duration_ms` | number, computed |
| `id` | number, required |
| `internal` | bool, computed |
| `internal_note` | string, computed |
| `modified_date` | string, computed |
| `name` | string, computed |
| `note` | string, computed |
| `object_id` | string, computed |
| `object_type` | string, computed |
| `remedy_collection_id` | number, computed |
| `remedy_template_id` | number, computed |
| `status` | string, computed |
| `tenant_id` | string, computed |

### Data source `contabo_role`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `access_all_resources` | bool, computed |
| `admin` | bool, computed |
| `customer_id` | string, computed |
| `id` | number, required |
| `name` | string, computed |
| `permissions` | set(object), computed |
| `permissions.actions` | set(string), computed |
| `permissions.api_name` | string, computed |
| `permissions.resources` | set(number), computed |
| `tenant_id` | string, computed |
| `type` | string, computed |

### Data source `contabo_role_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.role_id` | number, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `request_id` | string, optional |
| `role_id` | number, optional |
| `start_date` | string, optional |

### Data source `contabo_roles`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `api_name` | string, optional |
| `name` | string, optional |
| `roles` | list(object), computed |
| `roles.access_all_resources` | bool, computed |
| `roles.admin` | bool, computed |
| `roles.customer_id` | string, computed |
| `roles.id` | number, computed |
| `roles.name` | string, computed |
| `roles.permissions` | set(object), computed |
| `roles.permissions.actions` | set(string), computed |
| `roles.permissions.api_name` | string, computed |
| `roles.permissions.resources` | set(number), computed |
| `roles.tenant_id` | string, computed |
| `roles.type` | string, computed |
| `tag_name` | string, optional |
| `type` | string, optional |

### Data source `contabo_secret_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.secret_id` | number, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `request_id` | string, optional |
| `secret_id` | number, optional |
| `start_date` | string, optional |

### Data source `contabo_secrets`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `name` | string, optional |
| `secrets` | list(object), computed |
| `secrets.created_at` | string, computed |
| `secrets.customer_id` | string, computed |
| `secrets.id` | number, computed |
| `secrets.name` | string, computed |
| `secrets.tenant_id` | string, computed |
| `secrets.type` | string, computed |
| `secrets.updated_at` | string, computed |
| `type` | string, optional |

### Data source `contabo_snapshot_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.instance_id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.snapshot_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `instance_id` | number, optional |
| `request_id` | string, optional |
| `snapshot_id` | string, optional |
| `start_date` | string, optional |

### Data source `contabo_snapshots`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `instance_id` | number, required |
| `name` | string, optional |
| `snapshots` | list(object), computed |
| `snapshots.auto_delete_date` | string, computed |
| `snapshots.created_date` | string, computed |
| `snapshots.customer_id` | string, computed |
| `snapshots.description` | string, computed |
| `snapshots.id` | string, computed |
| `snapshots.image_id` | string, computed |
| `snapshots.image_name` | string, computed |
| `snapshots.instance_id` | number, computed |
| `snapshots.name` | string, computed |
| `snapshots.tenant_id` | string, computed |

### Data source `contabo_tag_assignment_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.resource_id` | string, computed |
| `entries.resource_type` | string, computed |
| `entries.tag_id` | number, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `request_id` | string, optional |
| `resource_id` | string, optional |
| `start_date` | string, optional |
| `tag_id` | number, optional |

### Data source `contabo_tag_assignments`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `resource_type` | string, optional |
| `tag_assignments` | list(object), computed |
| `tag_assignments.customer_id` | string, computed |
| `tag_assignments.resource_id` | string, computed |
| `tag_assignments.resource_name` | string, computed |
| `tag_assignments.resource_type` | string, computed |
| `tag_assignments.tag_id` | number, computed |
| `tag_assignments.tag_name` | string, computed |
| `tag_assignments.tenant_id` | string, computed |
| `tag_id` | number, required |

### Data source `contabo_tag_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tag_id` | number, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `request_id` | string, optional |
| `start_date` | string, optional |
| `tag_id` | number, optional |

### Data source `contabo_tags`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `name` | string, optional |
| `tags` | list(object), computed |
| `tags.color` | string, computed |
| `tags.customer_id` | string, computed |
| `tags.description` | string, computed |
| `tags.id` | number, computed |
| `tags.name` | string, computed |
| `tags.tenant_id` | string, computed |

### Data source `contabo_user`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `email` | string, computed |
| `email_verified` | bool, computed |
| `enabled` | bool, computed |
| `first_name` | string, computed |
| `id` | string, required |
| `last_name` | string, computed |
| `locale` | string, computed |
| `owner` | bool, computed |
| `roles` | set(number), computed |
| `secondary_email` | bool, computed |
| `secondary_email_address` | string, computed |
| `send_invoice_email` | bool, computed |
| `tenant_id` | string, computed |
| `totp` | bool, computed |

### Data source `contabo_user_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.user_id` | string, computed |
| `entries.username` | string, computed |
| `request_id` | string, optional |
| `start_date` | string, optional |
| `user_id` | string, optional |

### Data source `contabo_user_client`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `client_id` | string, computed |
| `customer_id` | string, computed |
| `id` | string, computed |
| `secret` | string, computed, **sensitive** |
| `tenant_id` | string, computed |

### Data source `contabo_user_is_password_set`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `is_password_set` | bool, computed |
| `tenant_id` | string, computed |
| `user_id` | string, optional |

### Data source `contabo_users`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `default` | bool, optional |
| `email` | string, optional |
| `enabled` | bool, optional |
| `owner` | bool, optional |
| `search` | string, optional |
| `users` | list(object), computed |
| `users.customer_id` | string, computed |
| `users.email` | string, computed |
| `users.email_verified` | bool, computed |
| `users.enabled` | bool, computed |
| `users.first_name` | string, computed |
| `users.id` | string, computed |
| `users.last_name` | string, computed |
| `users.locale` | string, computed |
| `users.owner` | bool, computed |
| `users.roles` | set(number), computed |
| `users.secondary_email` | bool, computed |
| `users.secondary_email_address` | string, computed |
| `users.send_invoice_email` | bool, computed |
| `users.tenant_id` | string, computed |
| `users.totp` | bool, computed |

### Data source `contabo_vip`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `data_center` | string, computed |
| `id` | string, computed |
| `ip` | string, required |
| `ip_version` | string, computed |
| `region` | string, computed |
| `resource_display_name` | string, computed |
| `resource_id` | string, computed |
| `resource_name` | string, computed |
| `resource_type` | string, computed |
| `tenant_id` | string, computed |
| `type` | string, computed |
| `v4` | object, computed |
| `v4.broadcast` | string, computed |
| `v4.gateway` | string, computed |
| `v4.ip` | string, computed |
| `v4.net` | string, computed |
| `v4.netmask_cidr` | number, computed |

### Data source `contabo_vip_audits`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `changed_by` | string, optional |
| `end_date` | string, optional |
| `entries` | list(object), computed |
| `entries.action` | string, computed |
| `entries.changed_by` | string, computed |
| `entries.changes` | string, computed |
| `entries.customer_id` | string, computed |
| `entries.id` | number, computed |
| `entries.request_id` | string, computed |
| `entries.tenant_id` | string, computed |
| `entries.timestamp` | string, computed |
| `entries.trace_id` | string, computed |
| `entries.username` | string, computed |
| `entries.vip_id` | string, computed |
| `request_id` | string, optional |
| `start_date` | string, optional |
| `vip_id` | string, optional |

### Data source `contabo_vips`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `data_center` | string, optional |
| `ips` | list(string), optional |
| `region` | string, optional |
| `resource_display_name` | string, optional |
| `resource_id` | string, optional |
| `resource_name` | string, optional |
| `resource_type` | string, optional |
| `type` | string, optional |
| `vips` | list(object), computed |
| `vips.customer_id` | string, computed |
| `vips.data_center` | string, computed |
| `vips.id` | string, computed |
| `vips.ip` | string, computed |
| `vips.ip_version` | string, computed |
| `vips.region` | string, computed |
| `vips.resource_display_name` | string, computed |
| `vips.resource_id` | string, computed |
| `vips.resource_name` | string, computed |
| `vips.resource_type` | string, computed |
| `vips.tenant_id` | string, computed |
| `vips.type` | string, computed |
| `vips.v4` | object, computed |
| `vips.v4.broadcast` | string, computed |
| `vips.v4.gateway` | string, computed |
| `vips.v4.ip` | string, computed |
| `vips.v4.net` | string, computed |
| `vips.v4.netmask_cidr` | number, computed |

### Ephemeral resource `contabo_account_token`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, required |
| `email` | string, required |
| `refresh_token` | string, computed, **sensitive** |
| `tenant_id` | string, required |
| `token` | string, computed, **sensitive** |

### Ephemeral resource `contabo_user_sso_token`: only in ours

| Attribute | Type and mode |
| --- | --- |
| `customer_id` | string, computed |
| `sso_token` | string, computed, **sensitive** |
| `tenant_id` | string, computed |
| `url` | string, computed, **sensitive** |


---

# Appendix B: replacement, defaults, validators and import ids in ours

The files named are in [`internal/provider`](https://github.com/ezintz/terraform-provider-contabo/tree/04c09da/internal/provider). Generated by `scripts/our_schema_behaviour.py`, which searches the source for these words. It can assign a line to a neighbouring attribute and misses rules made by helper functions, so check the line named. The rules of `contabo_instance` are in its plan code ([`internal/provider/instance_resource.go:287-354`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/internal/provider/instance_resource.go#L287-L354)), not in its schema. In the official provider only `contabo_image.image_url` replaces, and only two attributes have a default, each in the resource and the data source: `contabo_private_network.region` (`EU`) and `contabo_object_storage_bucket.public_sharing` (`false`).


#### account_default_resource.go: contabo_account_default

- Import: `contabo_account_default.main DE/12345`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `tenant_id` | Validators | 50 | `"tenant_id":   schema.StringAttribute{Required: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`.", Validators: p` |
| `customer_id` | Validators | 51 | `"customer_id": schema.StringAttribute{Required: true, MarkdownDescription: "Customer number of the account.", Validators: part},` |
| `user_id` | Default | 73 | `&contabo.MakeDefaultAccountParams{}, contabo.UserSwitchAccountDefaultRequest{Default: true})` |

#### dns_record_resource.go: contabo_dns_record

- Import: `contabo_dns_record.www example.com/12345`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `zone_name` | Validators | 46 | `Validators:          dnsZoneNameValidators(),` |
| `zone_name` | RequiresReplace | 47 | `PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},` |

#### dns_records_resource.go: contabo_dns_records

- Import: `contabo_dns_records.mail example.com/mx=12345,spf=12346`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `zone_name` | Validators | 48 | `Validators:          dnsZoneNameValidators(),` |
| `zone_name` | RequiresReplace | 49 | `PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `records` | Validators | 57 | `Validators: []validator.Object{dnsRecordValidator{}},` |

#### dns_zone_resource.go: contabo_dns_zone

- Import: yes

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `zone_name` | Validators | 39 | `Validators:    dnsZoneNameValidators(),` |
| `zone_name` | RequiresReplace | 40 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},` |

#### domain_auth_code_resource.go: contabo_domain_auth_code

- Import: none

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `domain` | Validators | 48 | `Validators:    domainNameRules(),` |
| `domain` | RequiresReplace | 49 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `triggers` | RequiresReplace | 54 | `PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},` |
| `auth_code` | Sensitive | 56 | `"auth_code":              schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "The auth code."},` |

#### domain_dnssec_resource.go: contabo_domain_dnssec

- Import: `contabo_domain_dnssec.main example.com`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `domain` | Validators | 55 | `Validators:    domainNameRules(),` |
| `domain` | RequiresReplace | 56 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `dnssec_keys` | Validators | 62 | `Validators: []validator.Set{` |

#### domain_handle_resource.go: contabo_domain_handle

- Import: `contabo_domain_handle.owner CA1234O1`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `handle_type` | RequiresReplace | 66 | `Required: true, PlanModifiers: replaces,` |
| `handle_type` | Validators | 68 | `Validators:          []validator.String{stringvalidator.OneOf("person", "organization")},` |
| `gender` | Validators | 77 | `Validators: []validator.String{stringvalidator.OneOf("male", "female", "na")},` |
| `legal_status` | Validators | 106 | `Validators: []validator.String{stringvalidator.OneOf("company", "association", "other")},` |
| `nic_it_entity_type` | Validators | 112 | `Validators: []validator.String{stringvalidator.OneOf("natural_person", "individual_firm", "non_profit",` |
| `pin` | Sensitive | 116 | `Optional: true, Sensitive: true,` |
| `pin` | Validators | 118 | `Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},` |
| `is_default` | Validators | 126 | `Validators: []validator.Bool{boolvalidator.Equals(true)},` |

#### domain_resource.go: contabo_domain

- Import: `contabo_domain.main example.com`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `domain` | Validators | 103 | `Validators:    domainNameRules(),` |
| `domain` | RequiresReplace | 104 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `nameservers` | Validators | 120 | `Validators:          []validator.Set{setvalidator.SizeAtLeast(1)},` |
| `hostname` | Validators | 125 | `Validators:          domainNameRules(),` |
| `auth_code` | Sensitive | 132 | `Optional: true, Sensitive: true,` |
| `auth_code` | Validators | 136 | `Validators: []validator.String{` |
| `auth_code_wo` | Sensitive | 142 | `Optional: true, Sensitive: true, WriteOnly: true,` |
| `auth_code_wo` | WriteOnly | 142 | `Optional: true, Sensitive: true, WriteOnly: true,` |
| `auth_code_wo` | Validators | 145 | `Validators: []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `resource_type` | Validators | 151 | `Validators: []validator.String{` |
| `resource_id` | Validators | 160 | `Validators: []validator.String{` |
| `cancel_reason` | Validators | 178 | `Validators: []validator.String{stringvalidator.OneOf(` |
| `cancel_reason_text` | Validators | 185 | `Validators: []validator.String{` |

#### domain_transfer_out_resource.go: contabo_domain_transfer_out

- Import: none

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `domain` | Validators | 48 | `Validators:    domainNameRules(),` |
| `domain` | RequiresReplace | 49 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `action` | Validators | 55 | `Validators:    []validator.String{stringvalidator.OneOf("confirm", "revoke")},` |
| `action` | RequiresReplace | 56 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `triggers` | RequiresReplace | 61 | `PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},` |

#### firewall_assignment_resource.go: contabo_firewall_assignment

- Import: `contabo_firewall_assignment.web b943b25a-c8b5-4570-9135-4bbaa7615b81/12345`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `firewall_id` | RequiresReplace | 57 | `PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `firewall_id` | Validators | 58 | `Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `instance_id` | RequiresReplace | 63 | `PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},` |

#### firewall_resource.go: contabo_firewall

- Import: `contabo_firewall.web b943b25a-c8b5-4570-9135-4bbaa7615b81`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `name` | Validators | 68 | `Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},` |
| `description` | Default | 73 | `Default:             stringdefault.StaticString(""),` |
| `description` | Validators | 75 | `Validators:          []validator.String{stringvalidator.LengthAtMost(255)},` |
| `status` | Default | 80 | `Default:  stringdefault.StaticString("active"),` |
| `status` | Validators | 83 | `Validators: []validator.String{stringvalidator.OneOf("active", "inactive")},` |
| `inbound` | Validators | 94 | `Validators: []validator.Object{noPortsForICMP{}},` |
| `protocol` | Validators | 100 | `Validators: []validator.String{stringvalidator.OneOf("tcp", "udp", "icmp", "")},` |
| `dest_ports` | Default | 106 | `Default:     noTexts,` |
| `dest_ports` | Validators | 110 | `Validators: []validator.List{` |
| `src_cidr` | Default | 118 | `Default: objectdefault.StaticValue(types.ObjectValueMust(` |
| `ipv4` | Default | 130 | `Default:     noTexts,` |
| `ipv4` | Validators | 133 | `Validators: []validator.List{listvalidator.ValueStringsAre(sourceRange{version: 4})},` |
| `ipv6` | Default | 139 | `Default:     noTexts,` |
| `ipv6` | Validators | 142 | `Validators: []validator.List{listvalidator.ValueStringsAre(sourceRange{version: 6})},` |
| `action` | Default | 149 | `Default:  stringdefault.StaticString("accept"),` |
| `action` | Validators | 153 | `Validators: []validator.String{stringvalidator.OneOf("accept")},` |
| `status` | Default | 158 | `Default:  stringdefault.StaticString("active"),` |
| `status` | Validators | 161 | `Validators: []validator.String{stringvalidator.OneOf("active", "inactive")},` |
| `display_name` | Default | 166 | `Default:             stringdefault.StaticString(""),` |

#### image_resource.go: contabo_image

- Import: `contabo_image.rocky 9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `name` | Validators | 72 | `Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `description` | Default | 77 | `Default:             stringdefault.StaticString(""),` |
| `url` | Validators | 85 | `Validators: []validator.String{` |
| `url` | RequiresReplace | 89 | `PlanModifiers: replaces,` |
| `os_type` | Validators | 95 | `Validators:    []validator.String{stringvalidator.OneOf("Windows", "Linux")},` |
| `os_type` | RequiresReplace | 96 | `PlanModifiers: replaces,` |
| `version` | Validators | 102 | `Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `version` | RequiresReplace | 103 | `PlanModifiers: replaces,` |

#### instance_command_resource.go: contabo_instance_restart, contabo_instance_rescue, contabo_instance_password_reset, contabo_instance_region_change

- Import: none

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `root_password` | RequiresReplace | 101 | `PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()}},` |
| `ssh_keys` | Validators | 102 | `"ssh_keys": schema.SetAttribute{Optional: true, ElementType: types.Int64Type, MarkdownDescription: keys, Validators: sshKeys,` |
| `ssh_keys` | RequiresReplace | 103 | `PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()}},` |
| `user_data` | Sensitive | 104 | `"user_data": schema.StringAttribute{Optional: true, Sensitive: true,` |
| `user_data` | RequiresReplace | 106 | `PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()}},` |
| `region` | Validators | 224 | `Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `region` | RequiresReplace | 225 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},` |
| `method` | Validators | 228 | `Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `method` | RequiresReplace | 229 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},` |

#### instance_resource.go: contabo_instance

- Import: `contabo_instance.web 12345`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `gateway` | Validators | 120 | `return schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: doc, Validators: checks,` |
| `user_data` | Sensitive | 171 | `"user_data": schema.StringAttribute{Optional: true, Sensitive: true,` |
| `license` | Validators | 178 | `Validators: []validator.String{stringvalidator.OneOf(licenses()...)}},` |
| `period` | Validators | 181 | `Validators:          []validator.Int64{int64validator.OneOf(1, 12, 24)}},` |
| `stop_method` | Default | 186 | `"stop_method": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(stopClean),` |
| `stop_method` | Validators | 190 | `Validators: []validator.String{stringvalidator.OneOf(stopClean, stopHard)}},` |
| `quantity` | Validators | 209 | `Validators: []validator.Int64{int64validator.AtLeast(1)}},` |
| `gpu_model` | RequiresReplace | 381 | `resp.RequiresReplace = append(resp.RequiresReplace, paths...)` |

#### object_storage_credential_regeneration_resource.go: contabo_object_storage_credential_regeneration

- Import: none

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `user_id` | Validators | 54 | `Validators:          notEmpty,` |
| `user_id` | RequiresReplace | 55 | `PlanModifiers:       replaces,` |
| `object_storage_id` | Validators | 60 | `Validators:          notEmpty,` |
| `object_storage_id` | RequiresReplace | 61 | `PlanModifiers:       replaces,` |
| `credential_id` | Validators | 66 | `Validators:          []validator.Int64{int64validator.AtLeast(1)},` |
| `credential_id` | RequiresReplace | 67 | `PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},` |
| `triggers` | RequiresReplace | 73 | `PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},` |
| `access_key` | Sensitive | 77 | `Sensitive:           true,` |
| `secret_key` | Sensitive | 82 | `Sensitive:           true,` |

#### object_storage_resource.go: contabo_object_storage

- Import: `contabo_object_storage.backup 4a6f95be-2ac0-4e3c-8eed-0dc67afed640`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `region` | Validators | 86 | `Validators:    []validator.String{stringvalidator.OneOf("EU", "US-central", "SIN")},` |
| `region` | RequiresReplace | 87 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `total_purchased_space_tb` | Validators | 95 | `Validators: []validator.Float64{float64validator.AtLeast(0), float64validator.NoneOf(0)},` |
| `display_name` | Validators | 106 | `Validators:    []validator.String{stringvalidator.LengthBetween(1, 255)},` |
| `state` | Validators | 117 | `Validators:          []validator.String{stringvalidator.OneOf("enabled", "disabled")},` |
| `size_limit_tb` | Validators | 123 | `Validators: []validator.Float64{float64validator.AtLeast(0)},` |

#### private_network_assignment_resource.go: contabo_private_network_assignment

- Import: `contabo_private_network_assignment.db 54321/12345`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `private_network_id` | RequiresReplace | 61 | `PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},` |
| `instance_id` | RequiresReplace | 66 | `PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},` |

#### private_network_resource.go: contabo_private_network

- Import: `contabo_private_network.backend 12345`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `name` | Validators | 51 | `Validators: []validator.String{` |
| `description` | Default | 59 | `Default:             stringdefault.StaticString(""),` |
| `description` | Validators | 61 | `Validators:          []validator.String{stringvalidator.LengthAtMost(255)},` |
| `region` | Default | 66 | `Default:  stringdefault.StaticString("EU"),` |
| `region` | Validators | 69 | `Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `region` | RequiresReplace | 70 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},` |

#### ptr_record_resource.go: contabo_ptr_record

- Import: `contabo_ptr_record.mail 192.0.2.10`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `ip` | Validators | 50 | `Validators:          []validator.String{ptrAddressValidator{}},` |
| `ip` | RequiresReplace | 53 | `stringplanmodifier.RequiresReplace(),` |
| `ptr` | Validators | 60 | `Validators: []validator.String{` |
| `ttl` | Validators | 71 | `Validators:    []validator.Int64{int64validator.Between(1, 1<<31-1)},` |
| `ttl` | RequiresReplace | 72 | `PlanModifiers: []planmodifier.Int64{ptrTTLModifier{}, int64planmodifier.RequiresReplaceIfConfigured()},` |

#### role_resource.go: contabo_role

- Import: `contabo_role.operators 12345`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `name` | Validators | 100 | `Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},` |
| `admin` | Default | 105 | `Default:  booldefault.StaticBool(false),` |
| `access_all_resources` | Default | 112 | `Default:  booldefault.StaticBool(false),` |
| `permissions` | Default | 119 | `Default:             setdefault.StaticValue(noPermissions),` |
| `api_name` | Validators | 128 | `Validators: []validator.String{stringvalidator.LengthBetween(1, 255)},` |
| `actions` | Validators | 134 | `Validators: []validator.Set{` |
| `resources` | Validators | 146 | `Validators: []validator.Set{` |

#### secret_resource.go: contabo_secret

- Import: `contabo_secret.root 12345`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `name` | Validators | 55 | `Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},` |
| `type` | Validators | 60 | `Validators:          []validator.String{stringvalidator.OneOf("password", "ssh")},` |
| `type` | RequiresReplace | 61 | `PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `value` | Sensitive | 65 | `Sensitive: true,` |
| `value` | Validators | 69 | `Validators: []validator.String{` |
| `value_wo` | Sensitive | 76 | `Sensitive: true,` |
| `value_wo` | WriteOnly | 77 | `WriteOnly: true,` |
| `value_wo` | Validators | 80 | `Validators: []validator.String{` |

#### snapshot_resource.go: contabo_snapshot

- Import: `contabo_snapshot.before_upgrade 12345/snap1628603855`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `instance_id` | Validators | 51 | `Validators:          []validator.Int64{int64validator.AtLeast(1)},` |
| `instance_id` | RequiresReplace | 52 | `PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},` |
| `name` | Validators | 57 | `Validators: []validator.String{` |
| `description` | Validators | 66 | `Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},` |

#### snapshot_rollback_resource.go: contabo_snapshot_rollback

- Import: none

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `instance_id` | Validators | 49 | `Validators:          []validator.Int64{int64validator.AtLeast(1)},` |
| `instance_id` | RequiresReplace | 50 | `PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},` |
| `snapshot_id` | Validators | 55 | `Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `snapshot_id` | RequiresReplace | 56 | `PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `triggers` | RequiresReplace | 62 | `PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},` |

#### tag_assignment_resource.go: contabo_tag_assignment

- Import: `contabo_tag_assignment.web 12345/instance/23456`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `tag_id` | Validators | 45 | `Validators:          []validator.Int64{int64validator.AtLeast(1)},` |
| `tag_id` | RequiresReplace | 46 | `PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},` |
| `resource_type` | Validators | 51 | `Validators:          taggableValidators(),` |
| `resource_type` | RequiresReplace | 52 | `PlanModifiers:       replaces,` |
| `resource_id` | Validators | 58 | `Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `resource_id` | RequiresReplace | 59 | `PlanModifiers: replaces,` |

#### tag_resource.go: contabo_tag

- Import: `contabo_tag.web 12345`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `name` | Validators | 48 | `Validators: []validator.String{` |
| `color` | Validators | 55 | `Validators: []validator.String{` |
| `description` | Default | 62 | `Default:             stringdefault.StaticString(""),` |
| `description` | Validators | 64 | `Validators: []validator.String{` |

#### troubleshooting_check_collection_resource.go: contabo_check_collection

- Import: yes

#### troubleshooting_check_resource.go: contabo_check

- Import: yes

#### troubleshooting_remedy_resource.go: contabo_remedy

- Import: yes

#### user_client_secret_resource.go: contabo_user_client_secret

- Import: none

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `triggers` | RequiresReplace | 51 | `PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},` |
| `secret` | Sensitive | 55 | `Sensitive: true,` |

#### user_command_resource.go: contabo_user_password_reset

- Import: none

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `user_id` | Validators | 101 | `Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `user_id` | RequiresReplace | 102 | `PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `triggers` | RequiresReplace | 108 | `PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},` |
| `triggers` | Validators | 116 | `Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},` |
| `triggers` | RequiresReplace | 117 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},` |

#### user_resource.go: contabo_user

- Import: `contabo_user.jane 6cdf5968-f9fe-4192-97c2-f349e813c5e8`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `first_name` | Validators | 58 | `Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},` |
| `last_name` | Validators | 63 | `Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},` |
| `email` | Validators | 71 | `Validators: []validator.String{` |
| `email` | RequiresReplace | 75 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(` |
| `email` | RequiresReplace | 76 | `func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {` |
| `email` | RequiresReplace | 77 | `resp.RequiresReplace = !strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString())` |
| `enabled` | Default | 87 | `Default:             booldefault.StaticBool(true),` |
| `locale` | Validators | 113 | `Validators:          []validator.String{stringvalidator.OneOf("de-DE", "de", "en-US", "en", "es-ES", "es", "pt-BR", "pt")},` |
| `roles` | Default | 119 | `Default:             setdefault.StaticValue(accountIDSet(nil)),` |
| `roles` | Validators | 121 | `Validators:          []validator.Set{setvalidator.ValueInt64sAre(int64validator.AtLeast(1))},` |

#### vip_assignment_resource.go: contabo_vip_assignment

- Import: `contabo_vip_assignment.web 203.0.113.10/instances/12345`

| Attribute | Behaviour | Line | Source |
| --- | --- | --- | --- |
| `ip` | Validators | 57 | `Validators:          []validator.String{ipv4Address{}},` |
| `ip` | RequiresReplace | 58 | `PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `resource_type` | Default | 63 | `Default:  stringdefault.StaticString("instances"),` |
| `resource_type` | Validators | 66 | `Validators:    []validator.String{stringvalidator.OneOf("instances", "bare-metal")},` |
| `resource_type` | RequiresReplace | 67 | `PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},` |
| `resource_id` | RequiresReplace | 72 | `PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},` |

---

# Appendix C: API operations the official provider calls

The files named are in official [`contabo`](https://github.com/contabo/terraform-provider-contabo/tree/v0.1.44/contabo). Generated by `scripts/official_operations.py`. Ours calls all of them; [`api/coverage.md`](https://github.com/ezintz/terraform-provider-contabo/blob/04c09da/api/coverage.md) names the file for each.

45 of 163 operations are called

| Operation | Method and path | Called at |
| --- | --- | --- |
| assignInstanceFirewall | `POST /v1/firewalls/{firewallId}/instances/{instanceId}` | resource_firewall.go:483 |
| assignInstancePrivateNetwork | `POST /v1/private-networks/{privateNetworkId}/instances/{instanceId}` | resource_private_networking.go:219 |
| cancelInstance | `POST /v1/compute/instances/{instanceId}/cancel` | resource_instance.go:525 |
| CancelObjectStorage | `PATCH /v1/object-storages/{objectStorageId}/cancel` | resource_object_storage.go:298 |
| createAssignment | `POST /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` | resource_tag_assignment.go:98 |
| createCustomImage | `POST /v1/compute/images` | resource_image.go:129 |
| createFirewall | `POST /v1/firewalls` | resource_firewall.go:197 |
| createInstance | `POST /v1/compute/instances` | resource_instance.go:338 |
| createObjectStorage | `POST /v1/object-storages` | resource_object_storage.go:155 |
| createPrivateNetwork | `POST /v1/private-networks` | resource_private_networking.go:177 |
| createSecret | `POST /v1/secrets` | resource_secrets.go:79 |
| createSnapshot | `POST /v1/compute/instances/{instanceId}/snapshots` | resource_snapshot.go:88 |
| createTag | `POST /v1/tags` | resource_tag.go:59 |
| deleteAssignment | `DELETE /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` | resource_tag_assignment.go:149 |
| deleteFirewall | `DELETE /v1/firewalls/{firewallId}` | resource_firewall.go:466 |
| deleteImage | `DELETE /v1/compute/images/{imageId}` | resource_image.go:219 |
| deletePrivateNetwork | `DELETE /v1/private-networks/{privateNetworkId}` | resource_private_networking.go:433 |
| deleteSecret | `DELETE /v1/secrets/{secretId}` | resource_secrets.go:194 |
| deleteSnapshot | `DELETE /v1/compute/instances/{instanceId}/snapshots/{snapshotId}` | resource_snapshot.go:172 |
| deleteTag | `DELETE /v1/tags/{tagId}` | resource_tag.go:171 |
| listObjectStorageCredentials | `GET /v1/users/{userId}/object-storages/credentials` | resource_object_storage_bucket.go:212 |
| patchFirewall | `PATCH /v1/firewalls/{firewallId}` | resource_firewall.go:390 |
| patchInstance | `PATCH /v1/compute/instances/{instanceId}` | resource_instance.go:445 |
| patchPrivateNetwork | `PATCH /v1/private-networks/{privateNetworkId}` | resource_private_networking.go:330 |
| putFirewall | `PUT /v1/firewalls/{firewallId}` | resource_firewall.go:434 |
| reinstallInstance | `PUT /v1/compute/instances/{instanceId}` | resource_instance.go:501 |
| retrieveAssignment | `GET /v1/tags/{tagId}/assignments/{resourceType}/{resourceId}` | data_source_tag_assignment.go:65, resource_tag_assignment.go:121 |
| retrieveFirewall | `GET /v1/firewalls/{firewallId}` | data_source_firewall.go:146, resource_firewall.go:331, resource_firewall.go:454, resource_firewall.go:513 |
| retrieveImage | `GET /v1/compute/images/{imageId}` | data_source_image.go:96, resource_image.go:152, resource_image.go:282 |
| retrieveInstance | `GET /v1/compute/instances/{instanceId}` | data_source_instance.go:268, resource_instance.go:680, utils.go:40 |
| retrieveObjectStorage | `GET /v1/object-storages/{objectStorageId}` | data_source_object_storage.go:125, resource_object_storage.go:187, resource_object_storage_bucket.go:195 |
| retrieveObjectStorageList | `GET /v1/object-storages` | data_source_object_storage.go:142 |
| retrievePrivateNetwork | `GET /v1/private-networks/{privateNetworkId}` | data_source_private_networking.go:164, resource_private_networking.go:273, resource_private_networking.go:420 |
| retrieveSecret | `GET /v1/secrets/{secretId}` | data_source_secret.go:70, resource_secrets.go:114 |
| retrieveSnapshot | `GET /v1/compute/instances/{instanceId}/snapshots/{snapshotId}` | data_source_snapshot.go:85, resource_snapshot.go:114 |
| retrieveTag | `GET /v1/tags/{tagId}` | data_source_tag.go:56, resource_tag.go:93 |
| unassignInstanceFirewall | `DELETE /v1/firewalls/{firewallId}/instances/{instanceId}` | resource_firewall.go:462, resource_firewall.go:497 |
| unassignInstancePrivateNetwork | `DELETE /v1/private-networks/{privateNetworkId}/instances/{instanceId}` | resource_private_networking.go:233, resource_private_networking.go:429 |
| updateImage | `PATCH /v1/compute/images/{imageId}` | resource_image.go:194 |
| updateObjectStorage | `PATCH /v1/object-storages/{objectStorageId}` | resource_object_storage.go:272 |
| updateSecret | `PATCH /v1/secrets/{secretId}` | resource_secrets.go:163 |
| updateSnapshot | `PATCH /v1/compute/instances/{instanceId}/snapshots/{snapshotId}` | resource_snapshot.go:146 |
| updateTag | `PATCH /v1/tags/{tagId}` | resource_tag.go:142 |
| upgradeInstance | `POST /v1/compute/instances/{instanceId}/upgrade` | resource_private_networking.go:252 |
| upgradeObjectStorage | `POST /v1/object-storages/{objectStorageId}/resize` | resource_object_storage.go:258 |

| Area of the API | Operations | Called by the official provider |
| --- | --- | --- |
| Check Collection Templates | 2 | 0 |
| Check Collections | 4 | 0 |
| Checks | 4 | 0 |
| DNS | 14 | 0 |
| DNS Audits | 2 | 0 |
| Domains | 17 | 0 |
| Domains Audits | 1 | 0 |
| Firewalls | 9 | 7 |
| Firewalls Audits | 1 | 0 |
| Handles | 6 | 0 |
| Handles Audits | 1 | 0 |
| Images | 6 | 4 |
| Images Audits | 1 | 0 |
| Instance Actions | 6 | 0 |
| Instance Actions Audits | 1 | 0 |
| Instances | 10 | 6 |
| Instances Audits | 1 | 0 |
| Object Storages | 8 | 6 |
| Object Storages Audits | 1 | 0 |
| Private Networks | 7 | 6 |
| Private Networks Audits | 1 | 0 |
| Remedies | 4 | 0 |
| Roles | 6 | 0 |
| Roles Audits | 1 | 0 |
| Secrets | 5 | 4 |
| Secrets Audits | 1 | 0 |
| Snapshots | 6 | 4 |
| Snapshots Audits | 1 | 0 |
| Tag Assignments | 4 | 3 |
| Tag Assignments Audits | 1 | 0 |
| Tags | 5 | 4 |
| Tags Audits | 1 | 0 |
| User Accounts | 3 | 0 |
| Users | 13 | 0 |
| Users Audits | 1 | 0 |
| Users Object Storage Credentials | 3 | 1 |
| VIP | 4 | 0 |
| Vip Audits | 1 | 0 |
