data "contabo_domain_dnssec_keys" "main" {
  domain = "example.com"
}

output "published_keys" {
  value = data.contabo_domain_dnssec_keys.main.keys[*].key
}
