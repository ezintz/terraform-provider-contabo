data "contabo_domain_tlds_contact_requirements" "all" {}

# Top-level domains that demand a presence in certain countries.
output "local_presence" {
  value = [for t in data.contabo_domain_tlds_contact_requirements.all.tlds : t.tld if try(t.local_presence.required, false)]
}
